package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"bookery/internal/ai"
)

var errNoAI = status(http.StatusConflict, "AI synopses aren't set up. An admin can add a provider under Settings.")

// aiConfig returns a zero Config if nothing is set up.
func (s *Server) aiConfig(ctx context.Context) (c ai.Config, err error) {
	var raw string
	err = s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'ai'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal([]byte(raw), &c)
}

type aiSettings struct {
	ai.Config
	KeySet bool `json:"keySet"`
}

func (s *Server) getAI(w http.ResponseWriter, r *http.Request, _ user) error {
	c, err := s.aiConfig(r.Context())
	if err != nil {
		return err
	}
	out := aiSettings{Config: c, KeySet: c.APIKey != ""}
	out.APIKey = "" // never leaves the server
	return writeJSON(w, http.StatusOK, out)
}

// readAI reads a config from the request, filling in the saved key.
func (s *Server) readAI(w http.ResponseWriter, r *http.Request) (ai.Config, error) {
	var c ai.Config
	if err := readJSON(w, r, &c); err != nil {
		return c, err
	}
	if c.Provider != ai.Anthropic && c.Provider != ai.OpenAI {
		return c, badRequest("Choose Anthropic or OpenAI.")
	}
	if c.APIKey = strings.TrimSpace(c.APIKey); c.APIKey == "" {
		old, err := s.aiConfig(r.Context())
		if err != nil {
			return c, err
		}
		// One provider's key is never sent to the other.
		if old.Provider != c.Provider || old.APIKey == "" {
			return c, badRequest("Enter the API key for this provider.")
		}
		c.APIKey = old.APIKey
	}
	return c, nil
}

func (s *Server) listModels(w http.ResponseWriter, r *http.Request, _ user) error {
	c, err := s.readAI(w, r)
	if err != nil {
		return err
	}
	models, err := s.ai.Models(r.Context(), c)
	if err != nil {
		slog.Warn("listing models failed", "provider", c.Provider, "error", err)
		return status(http.StatusBadGateway, "Couldn't load the models. Check the API key and the server's connection.")
	}
	return writeJSON(w, http.StatusOK, models)
}

func (s *Server) putAI(w http.ResponseWriter, r *http.Request, u user) error {
	c, err := s.readAI(w, r)
	if err != nil {
		return err
	}
	// Only a model the provider currently lists can be saved.
	models, err := s.ai.Models(r.Context(), c)
	if err != nil {
		slog.Warn("listing models failed", "provider", c.Provider, "error", err)
		return status(http.StatusBadGateway, "Couldn't check the model. Check the API key and the server's connection.")
	}
	listed := false
	for _, m := range models {
		listed = listed || m.ID == c.Model
	}
	if !listed {
		return badRequest("Choose a model from the list.")
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(r.Context(), `INSERT INTO settings VALUES ('ai', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, string(raw)); err != nil {
		return err
	}
	return s.getAI(w, r, u)
}

func (s *Server) deleteAI(w http.ResponseWriter, r *http.Request, _ user) error {
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM settings WHERE key = 'ai'`); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// describe writes a new synopsis into the book's description.
func (s *Server) describe(ctx context.Context, c ai.Config, b book) error {
	text, err := s.ai.Synopsis(ctx, c, ai.Book{Title: b.Title, Author: b.Author, Series: b.Series, Language: b.Language})
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE books SET description = ? WHERE id = ?`, text, b.ID)
	return err
}

func (s *Server) writeSynopsis(w http.ResponseWriter, r *http.Request, u user) error {
	b, err := s.loadBook(r, u)
	if err != nil {
		return err
	}
	c, err := s.aiConfig(r.Context())
	if err != nil {
		return err
	}
	if c.APIKey == "" {
		return errNoAI
	}
	if err := s.describe(r.Context(), c, b); errors.Is(err, ai.ErrUnknown) {
		return status(http.StatusUnprocessableEntity, "The model doesn't know this book, so nothing was changed. Check the title and author.")
	} else if err != nil {
		slog.Warn("synopsis failed", "book", b.ID, "error", err)
		msg := "The AI service returned an error."
		if u.Role == roleAdmin {
			msg += " " + err.Error()
		}
		return status(http.StatusBadGateway, msg)
	}
	return s.getBook(w, r, u)
}

// autoDescribe fills an empty description after a single upload, if the admin
// turned that on. A failure never fails the upload.
func (s *Server) autoDescribe(ctx context.Context, b book) book {
	c, err := s.aiConfig(ctx)
	if err != nil || !c.Auto || c.APIKey == "" || b.Description != "" {
		return b
	}
	if err := s.describe(ctx, c, b); err != nil {
		slog.Warn("automatic synopsis skipped", "book", b.ID, "error", err)
		return b
	}
	_ = s.db.QueryRowContext(ctx, `SELECT description FROM books WHERE id = ?`, b.ID).Scan(&b.Description)
	return b
}
