package api

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"net"
	"net/http"
	netmail "net/mail"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	roleAdmin  = "admin"
	roleMember = "member"

	cookieName = "bookery_session"
	sessionTTL = 30 * 24 * time.Hour
)

type user struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Role   string `json:"role"`
	Kindle string `json:"kindle"`
}

type account struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"`
	Kindle   string `json:"kindle"`
}

// validAddress accepts a bare address only, which also rules out header injection.
func validAddress(a string) bool {
	p, err := netmail.ParseAddress(a)
	return err == nil && p.Address == a && !strings.ContainsAny(a, "\r\n")
}

func (a *account) validate() error {
	a.Name, a.Email, a.Kindle = strings.TrimSpace(a.Name), strings.TrimSpace(a.Email), strings.TrimSpace(a.Kindle)
	switch {
	case a.Name == "":
		return badRequest("Enter a name.")
	case !validAddress(a.Email):
		return badRequest("Enter a valid email address.")
	case a.Kindle != "" && !validAddress(a.Kindle):
		return badRequest("Enter a valid Kindle address.")
	case a.Role != roleAdmin && a.Role != roleMember:
		return badRequest("Role must be admin or member.")
	}
	return nil
}

func hashPassword(p string) ([]byte, error) {
	if len(p) < 8 || len(p) > 72 {
		return nil, badRequest("Use a password of 8 to 72 characters.")
	}
	return bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
}

// dummyHash keeps the response time the same for unknown emails.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("no such user"), bcrypt.DefaultCost)

func tokenHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func (s *Server) currentUser(r *http.Request) (user, error) {
	var u user
	unauthorized := status(http.StatusUnauthorized, "Sign in to continue.")
	c, err := r.Cookie(cookieName)
	if err != nil {
		return u, unauthorized
	}
	err = s.db.QueryRowContext(r.Context(), `SELECT u.id, u.name, u.email, u.role, u.kindle
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash(c.Value), time.Now().Unix()).
		Scan(&u.ID, &u.Name, &u.Email, &u.Role, &u.Kindle)
	if errors.Is(err, sql.ErrNoRows) {
		return u, unauthorized
	}
	return u, err
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	token := rand.Text()
	now := time.Now()
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE expires_at <= ?`, now.Unix()); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(r.Context(), `INSERT INTO sessions VALUES (?,?,?)`,
		tokenHash(token), userID, now.Add(sessionTTL).Unix()); err != nil {
		return err
	}
	setCookie(w, r, token, int(sessionTTL.Seconds()))
	return nil
}

func setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		// Home installs are often plain HTTP, where a Secure cookie would be dropped.
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

func (s *Server) getStatus(w http.ResponseWriter, r *http.Request) error {
	var count int
	if err := s.db.QueryRowContext(r.Context(), `SELECT count(*) FROM users`).Scan(&count); err != nil {
		return err
	}
	formats := []string{".epub", ".pdf"}
	if s.tools.ebookConvert != "" {
		formats = append(formats, ".mobi", ".azw", ".azw3", ".fb2")
	}
	ai, err := s.aiConfig(r.Context())
	if err != nil {
		return err
	}
	out := map[string]any{"aiEnabled": ai.APIKey != "", "setupNeeded": count == 0, "user": nil, "formats": formats,
		"folderImport": s.imports.snapshot().Folder != ""}
	if u, err := s.currentUser(r); err == nil {
		out["user"] = u
	}
	return writeJSON(w, http.StatusOK, out)
}

// setup creates the first admin. It works only while there are no users.
func (s *Server) setup(w http.ResponseWriter, r *http.Request) error {
	var a account
	if err := readJSON(w, r, &a); err != nil {
		return err
	}
	a.Role = roleAdmin
	if err := a.validate(); err != nil {
		return err
	}
	hash, err := hashPassword(a.Password)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(r.Context(), `INSERT INTO users (name, email, password_hash, role, kindle)
		SELECT ?,?,?,?,? WHERE NOT EXISTS (SELECT 1 FROM users)`, a.Name, a.Email, hash, a.Role, a.Kindle)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status(http.StatusConflict, "Bookery is already set up. Sign in instead.")
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	if err := s.startSession(w, r, id); err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, user{id, a.Name, a.Email, a.Role, a.Kindle})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Email, Password string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	key := host + " " + strings.ToLower(in.Email)
	if !s.logins.attempt(key) {
		return status(http.StatusTooManyRequests, "Too many attempts. Wait 15 minutes and try again.")
	}

	var u user
	hash := dummyHash
	err = s.db.QueryRowContext(r.Context(), `SELECT id, name, email, role, kindle, password_hash FROM users WHERE email = ?`, in.Email).
		Scan(&u.ID, &u.Name, &u.Email, &u.Role, &u.Kindle, &hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(in.Password)) != nil || u.ID == 0 {
		return status(http.StatusUnauthorized, "Wrong email or password.")
	}
	s.logins.reset(key)
	if err := s.startSession(w, r, u.ID); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, u)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(cookieName); err == nil {
		if _, err := s.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE token_hash = ?`, tokenHash(c.Value)); err != nil {
			return err
		}
	}
	setCookie(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// limiter allows ten attempts per key in fifteen minutes.
type limiter struct {
	mu    sync.Mutex
	until time.Time
	count map[string]int
}

func (l *limiter) attempt(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now := time.Now(); now.After(l.until) {
		l.until, l.count = now.Add(15*time.Minute), map[string]int{}
	}
	l.count[key]++
	return l.count[key] <= 10
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.count, key)
}
