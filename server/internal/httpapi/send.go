package httpapi

import (
	"net/http"

	"github.com/Patrick-Vogt/bookery/server/internal/account"
	"github.com/Patrick-Vogt/bookery/server/internal/mail"
)

type sentResponse struct {
	SentTo string `json:"sentTo"`
}

func (s *Server) sendBook(w http.ResponseWriter, r *http.Request, user account.User) error {
	bookID, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.Delivery.SendBook(r.Context(), user, bookID); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, sentResponse{SentTo: user.KindleAddress})
}

func (s *Server) listSends(w http.ResponseWriter, r *http.Request, user account.User) error {
	history, err := s.Delivery.History(r.Context(), user.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, history)
}

// mailSettingsResponse never contains the password.
type mailSettingsResponse struct {
	mail.Config
	HasPassword bool `json:"passwordSet"`
}

func (s *Server) getMailSettings(w http.ResponseWriter, r *http.Request, _ account.User) error {
	config, err := s.Delivery.MailSettings(r.Context())
	if err != nil {
		return err
	}
	response := mailSettingsResponse{Config: config, HasPassword: config.Password != ""}
	response.Password = ""
	return writeJSON(w, http.StatusOK, response)
}

func (s *Server) saveMailSettings(w http.ResponseWriter, r *http.Request, admin account.User) error {
	var config mail.Config
	if err := readJSON(w, r, &config); err != nil {
		return err
	}
	if err := s.Delivery.SaveMailSettings(r.Context(), config); err != nil {
		return err
	}
	return s.getMailSettings(w, r, admin)
}

func (s *Server) sendTestMail(w http.ResponseWriter, r *http.Request, admin account.User) error {
	if err := s.Delivery.SendTest(r.Context(), admin.Email); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, sentResponse{SentTo: admin.Email})
}
