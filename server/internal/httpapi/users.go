package httpapi

import (
	"net/http"

	"github.com/Patrick-Vogt/bookery/server/internal/account"
)

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request, _ account.User) error {
	users, err := s.Accounts.List(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, users)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request, _ account.User) error {
	var details account.Details
	if err := readJSON(w, r, &details); err != nil {
		return err
	}
	user, err := s.Accounts.Create(r.Context(), details)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, user)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request, admin account.User) error {
	userID, err := pathID(r)
	if err != nil {
		return err
	}
	var details account.Details
	if err := readJSON(w, r, &details); err != nil {
		return err
	}
	user, err := s.Accounts.Update(r.Context(), admin.ID, userID, details)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, user)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request, admin account.User) error {
	userID, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.Accounts.Delete(r.Context(), admin.ID, userID); err != nil {
		return err
	}
	return writeNoContent(w)
}

func (s *Server) updateProfile(w http.ResponseWriter, r *http.Request, user account.User) error {
	var change account.ProfileChange
	if err := readJSON(w, r, &change); err != nil {
		return err
	}
	updated, isPasswordChanged, err := s.Accounts.UpdateProfile(r.Context(), user, change)
	if err != nil {
		return err
	}
	// Every session ended, so give this device a new one.
	if isPasswordChanged {
		if err := s.signIn(w, r, user.ID); err != nil {
			return err
		}
	}
	return writeJSON(w, http.StatusOK, updated)
}
