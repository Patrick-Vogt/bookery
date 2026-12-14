package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/Patrick-Vogt/bookery/server/internal/account"
	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
	"github.com/Patrick-Vogt/bookery/server/internal/synopsis"
)

// aiSettingsResponse never contains the API key.
type aiSettingsResponse struct {
	synopsis.Config
	HasAPIKey bool `json:"keySet"`
}

func (s *Server) getAISettings(w http.ResponseWriter, r *http.Request, _ account.User) error {
	config, err := s.Synopses.Config(r.Context())
	if err != nil {
		return err
	}
	response := aiSettingsResponse{Config: config, HasAPIKey: config.APIKey != ""}
	response.APIKey = ""
	return writeJSON(w, http.StatusOK, response)
}

func (s *Server) listModels(w http.ResponseWriter, r *http.Request, _ account.User) error {
	var config synopsis.Config
	if err := readJSON(w, r, &config); err != nil {
		return err
	}
	models, err := s.Synopses.Models(r.Context(), config)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, models)
}

func (s *Server) saveAISettings(w http.ResponseWriter, r *http.Request, admin account.User) error {
	var config synopsis.Config
	if err := readJSON(w, r, &config); err != nil {
		return err
	}
	if err := s.Synopses.Save(r.Context(), config); err != nil {
		return err
	}
	return s.getAISettings(w, r, admin)
}

func (s *Server) disableAI(w http.ResponseWriter, r *http.Request, _ account.User) error {
	if err := s.Synopses.Disable(r.Context()); err != nil {
		return err
	}
	return writeNoContent(w)
}

func (s *Server) writeSynopsis(w http.ResponseWriter, r *http.Request, user account.User) error {
	bookID, err := pathID(r)
	if err != nil {
		return err
	}
	err = s.Synopses.Write(r.Context(), user.ID, bookID)
	var providerError *synopsis.ProviderError
	if errors.As(err, &providerError) {
		slog.Warn("synopsis failed", "book", bookID, "error", providerError)
		message := "The AI service returned an error."
		if user.IsAdmin() {
			message += " " + providerError.Error()
		}
		return apperror.New(apperror.KindUpstream, message)
	}
	if err != nil {
		return err
	}
	return s.writeBook(w, r, user, http.StatusOK, bookID)
}
