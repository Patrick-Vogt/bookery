// Package httpapi exposes Bookery's services over HTTP. Handlers only translate
// between requests and the services; the rules live in the service packages.
package httpapi

import (
	"context"
	"net/http"

	"github.com/Patrick-Vogt/bookery/server/internal/account"
	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
	"github.com/Patrick-Vogt/bookery/server/internal/delivery"
	"github.com/Patrick-Vogt/bookery/server/internal/library"
	"github.com/Patrick-Vogt/bookery/server/internal/synopsis"
)

// Services are what the API needs to do its work.
type Services struct {
	Accounts *account.Service
	Library  *library.Library
	Importer *library.Importer
	Delivery *delivery.Service
	Synopses *synopsis.Service
}

// Server handles all requests.
type Server struct {
	Services
	// lifetime is cancelled on shutdown; it bounds work that outlives a request.
	lifetime context.Context
	webDir   string
}

// New returns a Server. An empty webDir serves the API without the dashboard.
func New(lifetime context.Context, services Services, webDir string) *Server {
	return &Server{Services: services, lifetime: lifetime, webDir: webDir}
}

type (
	// publicHandler serves anyone.
	publicHandler func(http.ResponseWriter, *http.Request) error
	// userHandler serves a signed-in person.
	userHandler func(http.ResponseWriter, *http.Request, account.User) error
)

// Handler returns the router with all routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	public := func(pattern string, handle publicHandler) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handle(w, r); err != nil {
				writeError(w, r, err)
			}
		})
	}
	signedIn := func(pattern string, handle userHandler) {
		public(pattern, func(w http.ResponseWriter, r *http.Request) error {
			user, err := s.currentUser(r)
			if err != nil {
				return err
			}
			return handle(w, r, user)
		})
	}
	adminOnly := func(pattern string, handle userHandler) {
		signedIn(pattern, func(w http.ResponseWriter, r *http.Request, user account.User) error {
			if !user.IsAdmin() {
				return apperror.New(apperror.KindForbidden, "Only admins can do this.")
			}
			return handle(w, r, user)
		})
	}

	public("GET /api/status", s.getStatus)
	public("POST /api/setup", s.setUp)
	public("POST /api/login", s.logIn)
	public("POST /api/logout", s.logOut)
	signedIn("PUT /api/me", s.updateProfile)

	adminOnly("GET /api/users", s.listUsers)
	adminOnly("POST /api/users", s.createUser)
	adminOnly("PUT /api/users/{id}", s.updateUser)
	adminOnly("DELETE /api/users/{id}", s.deleteUser)

	adminOnly("GET /api/settings/mail", s.getMailSettings)
	adminOnly("PUT /api/settings/mail", s.saveMailSettings)
	adminOnly("POST /api/settings/mail/test", s.sendTestMail)

	adminOnly("GET /api/settings/ai", s.getAISettings)
	adminOnly("PUT /api/settings/ai", s.saveAISettings)
	adminOnly("DELETE /api/settings/ai", s.disableAI)
	adminOnly("POST /api/settings/ai/models", s.listModels)

	signedIn("GET /api/books", s.listBooks)
	signedIn("POST /api/books", s.uploadBook)
	signedIn("GET /api/books/{id}", s.getBook)
	signedIn("PUT /api/books/{id}", s.updateBook)
	adminOnly("DELETE /api/books/{id}", s.deleteBook)
	signedIn("GET /api/books/{id}/cover", s.getCover)
	signedIn("PUT /api/books/{id}/cover", s.replaceCover)
	signedIn("PUT /api/books/{id}/read", s.setRead)
	signedIn("POST /api/books/{id}/send", s.sendBook)
	signedIn("POST /api/books/{id}/synopsis", s.writeSynopsis)
	signedIn("GET /api/sends", s.listSends)

	adminOnly("GET /api/import", s.getImport)
	adminOnly("POST /api/import", s.startImport)

	// Unknown API paths answer with JSON instead of the dashboard's files.
	public("/api/", func(http.ResponseWriter, *http.Request) error { return apperror.NotFound() })
	if s.webDir != "" {
		mux.Handle("/", http.FileServer(http.Dir(s.webDir)))
	}

	// Rejects state-changing requests that a browser sends from another site.
	return securityHeaders(http.NewCrossOriginProtection().Handler(mux))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}
