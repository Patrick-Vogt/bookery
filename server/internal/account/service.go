package account

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
)

// Service manages accounts stored in the database.
type Service struct {
	db       *sql.DB
	attempts *loginLimiter
}

// NewService returns a Service on db.
func NewService(db *sql.DB) *Service {
	return &Service{db: db, attempts: &loginLimiter{}}
}

// HasUsers reports whether the first account was created.
func (s *Service) HasUsers(ctx context.Context) (bool, error) {
	var hasUsers bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&hasUsers)
	return hasUsers, err
}

// CreateFirstAdmin sets Bookery up. It works only while there are no users.
func (s *Service) CreateFirstAdmin(ctx context.Context, details Details) (User, error) {
	details.Role = RoleAdmin
	// The condition is part of the insert, so two setups can't both succeed.
	user, inserted, err := s.insert(ctx, details, `INSERT INTO users (name, email, password_hash, role, kindle)
		SELECT ?, ?, ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM users)`)
	if err == nil && !inserted {
		return User{}, apperror.New(apperror.KindConflict, "Bookery is already set up. Sign in instead.")
	}
	return user, err
}

// Create adds a person with the password the admin chose.
func (s *Service) Create(ctx context.Context, details Details) (User, error) {
	user, _, err := s.insert(ctx, details, `INSERT INTO users (name, email, password_hash, role, kindle)
		VALUES (?, ?, ?, ?, ?)`)
	return user, err
}

func (s *Service) insert(ctx context.Context, details Details, query string) (User, bool, error) {
	if err := details.validate(); err != nil {
		return User{}, false, err
	}
	passwordHash, err := hashPassword(details.Password)
	if err != nil {
		return User{}, false, err
	}
	result, err := s.db.ExecContext(ctx, query,
		details.Name, details.Email, passwordHash, details.Role, details.KindleAddress)
	if err != nil {
		return User{}, false, explainDuplicateEmail(err)
	}
	if rows, err := result.RowsAffected(); err != nil || rows == 0 {
		return User{}, false, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return User{}, false, err
	}
	return details.user(id), true, nil
}

func (d Details) user(id int64) User {
	return User{ID: id, Name: d.Name, Email: d.Email, Role: d.Role, KindleAddress: d.KindleAddress}
}

// List returns everyone, sorted by name.
func (s *Service) List(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, email, role, kindle FROM users ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	users := []User{}
	for rows.Next() {
		var user User
		if err := rows.Scan(&user.ID, &user.Name, &user.Email, &user.Role, &user.KindleAddress); err != nil {
			return nil, fmt.Errorf("read user: %w", err)
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

// Update lets an admin edit anyone. An empty password keeps the old one.
func (s *Service) Update(ctx context.Context, actingAdminID, userID int64, details Details) (User, error) {
	if err := details.validate(); err != nil {
		return User{}, err
	}
	isSelf := userID == actingAdminID
	// Admins can't demote themselves, so there is always at least one.
	if isSelf && details.Role != RoleAdmin {
		return User{}, apperror.Invalid("You can't remove your own admin role.")
	}
	var passwordHash []byte // nil keeps the stored hash
	if details.Password != "" {
		var err error
		if passwordHash, err = hashPassword(details.Password); err != nil {
			return User{}, err
		}
	}
	result, err := s.db.ExecContext(ctx, `UPDATE users
		SET name = ?, email = ?, role = ?, kindle = ?, password_hash = coalesce(?, password_hash)
		WHERE id = ?`,
		details.Name, details.Email, details.Role, details.KindleAddress, passwordHash, userID)
	if err != nil {
		return User{}, explainDuplicateEmail(err)
	}
	if rows, err := result.RowsAffected(); err != nil {
		return User{}, err
	} else if rows == 0 {
		return User{}, apperror.NotFound()
	}
	if passwordHash != nil && !isSelf {
		if err := s.EndAllSessions(ctx, userID); err != nil {
			return User{}, err
		}
	}
	return details.user(userID), nil
}

// Delete removes a person, but never the admin who is asking.
func (s *Service) Delete(ctx context.Context, actingAdminID, userID int64) error {
	if userID == actingAdminID {
		return apperror.Invalid("You can't delete your own account.")
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, userID)
	return err
}

// UpdateProfile applies a person's own changes. A new password signs them out
// everywhere, so the caller has to start a new session when isPasswordChanged.
func (s *Service) UpdateProfile(ctx context.Context, user User, change ProfileChange) (updated User, isPasswordChanged bool, err error) {
	details := Details{Name: change.Name, Email: user.Email, Role: user.Role, KindleAddress: change.KindleAddress}
	if err := details.validate(); err != nil {
		return User{}, false, err
	}
	var passwordHash []byte
	if change.NewPassword != "" {
		if passwordHash, err = s.hashReplacement(ctx, user.ID, change); err != nil {
			return User{}, false, err
		}
	}
	_, err = s.db.ExecContext(ctx,
		`UPDATE users SET name = ?, kindle = ?, password_hash = coalesce(?, password_hash) WHERE id = ?`,
		details.Name, details.KindleAddress, passwordHash, user.ID)
	if err != nil {
		return User{}, false, fmt.Errorf("update profile: %w", err)
	}
	if passwordHash != nil {
		if err := s.EndAllSessions(ctx, user.ID); err != nil {
			return User{}, false, err
		}
	}
	return details.user(user.ID), passwordHash != nil, nil
}

// hashReplacement hashes a new password after checking the current one.
func (s *Service) hashReplacement(ctx context.Context, userID int64, change ProfileChange) ([]byte, error) {
	var currentHash []byte
	err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&currentHash)
	if err != nil {
		return nil, fmt.Errorf("read password: %w", err)
	}
	if bcrypt.CompareHashAndPassword(currentHash, []byte(change.CurrentPassword)) != nil {
		return nil, apperror.Invalid("Your current password is wrong.")
	}
	return hashPassword(change.NewPassword)
}

// unknownUserHash keeps the response time the same for unknown emails.
var unknownUserHash, _ = bcrypt.GenerateFromPassword([]byte("no such user"), bcrypt.DefaultCost)

// Authenticate checks an email and password. clientAddress is used to slow down
// someone who keeps guessing.
func (s *Service) Authenticate(ctx context.Context, clientAddress, email, password string) (User, error) {
	attemptKey := clientAddress + " " + strings.ToLower(email)
	if !s.attempts.allow(attemptKey) {
		return User{}, apperror.New(apperror.KindTooManyRequests, "Too many attempts. Wait 15 minutes and try again.")
	}

	var user User
	passwordHash := unknownUserHash
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, email, role, kindle, password_hash FROM users WHERE email = ?`, email).
		Scan(&user.ID, &user.Name, &user.Email, &user.Role, &user.KindleAddress, &passwordHash)
	isUnknownEmail := errors.Is(err, sql.ErrNoRows)
	if err != nil && !isUnknownEmail {
		return User{}, fmt.Errorf("find user: %w", err)
	}
	isWrongPassword := bcrypt.CompareHashAndPassword(passwordHash, []byte(password)) != nil
	if isWrongPassword || isUnknownEmail {
		return User{}, apperror.New(apperror.KindUnauthorized, "Wrong email or password.")
	}
	s.attempts.reset(attemptKey)
	return user, nil
}

func explainDuplicateEmail(err error) error {
	if strings.Contains(err.Error(), "UNIQUE constraint failed: users.email") {
		return apperror.New(apperror.KindConflict, "That email is already in use.")
	}
	return err
}
