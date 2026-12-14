package account

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
)

// SessionLifetime is how long a sign-in stays valid.
const SessionLifetime = 30 * 24 * time.Hour

var errNotSignedIn = apperror.New(apperror.KindUnauthorized, "Sign in to continue.")

// StartSession returns a new secret token for the user. Only its hash is stored.
func (s *Service) StartSession(ctx context.Context, userID int64) (string, error) {
	now := time.Now()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.Unix()); err != nil {
		return "", fmt.Errorf("remove expired sessions: %w", err)
	}
	token := rand.Text()
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
		hashToken(token), userID, now.Add(SessionLifetime).Unix())
	if err != nil {
		return "", fmt.Errorf("start session: %w", err)
	}
	return token, nil
}

// SessionUser returns the person who holds the token.
func (s *Service) SessionUser(ctx context.Context, token string) (User, error) {
	var user User
	err := s.db.QueryRowContext(ctx, `SELECT u.id, u.name, u.email, u.role, u.kindle
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`, hashToken(token), time.Now().Unix()).
		Scan(&user.ID, &user.Name, &user.Email, &user.Role, &user.KindleAddress)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, errNotSignedIn
	}
	return user, err
}

// EndSession signs one device out.
func (s *Service) EndSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// EndAllSessions signs a person out everywhere.
func (s *Service) EndAllSessions(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	return err
}

func hashToken(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}
