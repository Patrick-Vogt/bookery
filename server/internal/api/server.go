// Package api is the HTTP interface of Bookery.
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"bookery/internal/ai"
	"bookery/internal/mail"
)

// Config holds the settings that come from the environment.
type Config struct {
	DataDir   string // books, covers and temporary files
	ImportDir string // server folder for bulk import; empty disables it
	WebDir    string // built dashboard; empty serves the API only
}

// Server handles all requests.
type Server struct {
	db      *sql.DB
	ctx     context.Context // cancelled on shutdown; bounds background work
	dataDir string
	webDir  string
	imports importer
	tools   tools
	ai      ai.Client
	// converting serialises Calibre runs.
	converting sync.Mutex
	logins     limiter
	send       func(context.Context, mail.Config, mail.Message) error
}

// New prepares the data folder and returns a server.
func New(ctx context.Context, db *sql.DB, cfg Config) (*Server, error) {
	for _, dir := range []string{"books", "tmp"} {
		if err := os.MkdirAll(filepath.Join(cfg.DataDir, dir), 0o750); err != nil {
			return nil, fmt.Errorf("create data folder: %w", err)
		}
	}
	s := &Server{db: db, ctx: ctx, dataDir: cfg.DataDir, webDir: cfg.WebDir, send: mail.Send, tools: findTools()}
	s.imports.state.Folder = cfg.ImportDir
	return s, nil
}

// Wait blocks until background work has stopped.
func (s *Server) Wait() { s.imports.wg.Wait() }

type handler func(w http.ResponseWriter, r *http.Request, u user) error

// Handler returns the router.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	open := func(pattern string, h func(http.ResponseWriter, *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) { s.fail(w, r, h(w, r)) })
	}
	signedIn := func(pattern string, h handler) {
		open(pattern, func(w http.ResponseWriter, r *http.Request) error {
			u, err := s.currentUser(r)
			if err != nil {
				return err
			}
			return h(w, r, u)
		})
	}
	admin := func(pattern string, h handler) {
		signedIn(pattern, func(w http.ResponseWriter, r *http.Request, u user) error {
			if u.Role != roleAdmin {
				return status(http.StatusForbidden, "Only admins can do this.")
			}
			return h(w, r, u)
		})
	}

	open("GET /api/status", s.getStatus)
	open("POST /api/setup", s.setup)
	open("POST /api/login", s.login)
	open("POST /api/logout", s.logout)
	signedIn("PUT /api/me", s.updateMe)

	admin("GET /api/users", s.listUsers)
	admin("POST /api/users", s.createUser)
	admin("PUT /api/users/{id}", s.updateUser)
	admin("DELETE /api/users/{id}", s.deleteUser)

	admin("GET /api/settings/mail", s.getMail)
	admin("PUT /api/settings/mail", s.putMail)
	admin("POST /api/settings/mail/test", s.testMail)

	admin("GET /api/settings/ai", s.getAI)
	admin("PUT /api/settings/ai", s.putAI)
	admin("DELETE /api/settings/ai", s.deleteAI)
	admin("POST /api/settings/ai/models", s.listModels)

	signedIn("GET /api/books", s.listBooks)
	signedIn("POST /api/books/{id}/synopsis", s.writeSynopsis)
	signedIn("POST /api/books", s.uploadBook)
	signedIn("GET /api/books/{id}", s.getBook)
	signedIn("PUT /api/books/{id}", s.updateBook)
	admin("DELETE /api/books/{id}", s.deleteBook)
	signedIn("GET /api/books/{id}/cover", s.getCover)
	signedIn("PUT /api/books/{id}/cover", s.putCover)
	signedIn("PUT /api/books/{id}/read", s.setRead)
	signedIn("POST /api/books/{id}/send", s.sendBook)
	signedIn("GET /api/sends", s.listSends)

	admin("GET /api/import", s.getImport)
	admin("POST /api/import", s.postImport)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		s.fail(w, r, status(http.StatusNotFound, "Not found."))
	})
	if s.webDir != "" {
		mux.Handle("/", http.FileServer(http.Dir(s.webDir)))
	}

	// Rejects state-changing requests that a browser sends from another site.
	return headers(http.NewCrossOriginProtection().Handler(mux))
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// apiError is an error whose message is meant for the person using the app.
type apiError struct {
	code int
	msg  string
}

func (e apiError) Error() string { return e.msg }

func status(code int, msg string) error { return apiError{code, msg} }

func badRequest(msg string) error { return status(http.StatusBadRequest, msg) }

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	var e apiError
	switch {
	case errors.As(err, &e):
	case errors.Is(err, sql.ErrNoRows):
		e = apiError{http.StatusNotFound, "Not found."}
	default:
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		e = apiError{http.StatusInternalServerError, "Something went wrong. Check the server log."}
	}
	writeJSON(w, e.code, map[string]string{"error": e.msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) error {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	return json.NewEncoder(w).Encode(v)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := d.Decode(v); err != nil {
		return badRequest("The request is not valid JSON.")
	}
	return nil
}
