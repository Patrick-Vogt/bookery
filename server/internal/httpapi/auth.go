package httpapi

import (
	"net"
	"net/http"

	"github.com/Patrick-Vogt/bookery/server/internal/account"
	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
)

const sessionCookie = "bookery_session"

// currentUser returns who sent the request.
func (s *Server) currentUser(r *http.Request) (account.User, error) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return account.User{}, apperror.New(apperror.KindUnauthorized, "Sign in to continue.")
	}
	return s.Accounts.SessionUser(r.Context(), cookie.Value)
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request, userID int64) error {
	token, err := s.Accounts.StartSession(r.Context(), userID)
	if err != nil {
		return err
	}
	setSessionCookie(w, r, token, int(account.SessionLifetime.Seconds()))
	return nil
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAgeSeconds int) {
	// Home installs are often plain HTTP, where a Secure cookie would be dropped.
	isHTTPS := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAgeSeconds,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS,
	})
}

// statusResponse tells the dashboard which screen to show.
type statusResponse struct {
	NeedsSetup      bool          `json:"setupNeeded"`
	User            *account.User `json:"user"` // null when signed out
	Formats         []string      `json:"formats"`
	CanImportFolder bool          `json:"folderImport"`
	IsAIEnabled     bool          `json:"aiEnabled"`
}

func (s *Server) getStatus(w http.ResponseWriter, r *http.Request) error {
	hasUsers, err := s.Accounts.HasUsers(r.Context())
	if err != nil {
		return err
	}
	aiConfig, err := s.Synopses.Config(r.Context())
	if err != nil {
		return err
	}
	response := statusResponse{
		NeedsSetup:      !hasUsers,
		Formats:         s.Library.AcceptedExtensions(),
		CanImportFolder: s.Importer.IsEnabled(),
		IsAIEnabled:     aiConfig.APIKey != "",
	}
	// Being signed out is a normal answer here, not a failure.
	if user, err := s.currentUser(r); err == nil {
		response.User = &user
	}
	return writeJSON(w, http.StatusOK, response)
}

// setUp creates the first admin and signs them in.
func (s *Server) setUp(w http.ResponseWriter, r *http.Request) error {
	var details account.Details
	if err := readJSON(w, r, &details); err != nil {
		return err
	}
	user, err := s.Accounts.CreateFirstAdmin(r.Context(), details)
	if err != nil {
		return err
	}
	if err := s.signIn(w, r, user.ID); err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, user)
}

func (s *Server) logIn(w http.ResponseWriter, r *http.Request) error {
	var credentials struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &credentials); err != nil {
		return err
	}
	clientAddress, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		clientAddress = r.RemoteAddr
	}
	user, err := s.Accounts.Authenticate(r.Context(), clientAddress, credentials.Email, credentials.Password)
	if err != nil {
		return err
	}
	if err := s.signIn(w, r, user.ID); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, user)
}

func (s *Server) logOut(w http.ResponseWriter, r *http.Request) error {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		if err := s.Accounts.EndSession(r.Context(), cookie.Value); err != nil {
			return err
		}
	}
	setSessionCookie(w, r, "", -1)
	return writeNoContent(w)
}
