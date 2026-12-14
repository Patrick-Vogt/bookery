// Package account manages people, their passwords and their sessions.
package account

import (
	"net/mail"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
)

// Role decides what a person may do.
type Role string

// The two roles.
const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

// User is a person who can sign in.
type User struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	Role          Role   `json:"role"`
	KindleAddress string `json:"kindle"`
}

// IsAdmin reports whether the user may manage Bookery.
func (u User) IsAdmin() bool { return u.Role == RoleAdmin }

// Details is what an admin enters about a person.
type Details struct {
	Name          string `json:"name"`
	Email         string `json:"email"`
	Password      string `json:"password"`
	Role          Role   `json:"role"`
	KindleAddress string `json:"kindle"`
}

// ProfileChange is what people may change about themselves.
type ProfileChange struct {
	Name            string `json:"name"`
	KindleAddress   string `json:"kindle"`
	NewPassword     string `json:"password"` // empty keeps the current one
	CurrentPassword string `json:"currentPassword"`
}

const (
	minPasswordLength = 8
	maxPasswordLength = 72 // bcrypt ignores anything longer
)

// IsEmailAddress accepts a bare address only, which also rules out header injection.
func IsEmailAddress(address string) bool {
	parsed, err := mail.ParseAddress(address)
	return err == nil && parsed.Address == address && !strings.ContainsAny(address, "\r\n")
}

// validate trims the fields and checks them. The password is checked when hashed.
func (d *Details) validate() error {
	d.Name = strings.TrimSpace(d.Name)
	d.Email = strings.TrimSpace(d.Email)
	d.KindleAddress = strings.TrimSpace(d.KindleAddress)

	hasKindle := d.KindleAddress != ""
	switch {
	case d.Name == "":
		return apperror.Invalid("Enter a name.")
	case !IsEmailAddress(d.Email):
		return apperror.Invalid("Enter a valid email address.")
	case hasKindle && !IsEmailAddress(d.KindleAddress):
		return apperror.Invalid("Enter a valid Kindle address.")
	case d.Role != RoleAdmin && d.Role != RoleMember:
		return apperror.Invalid("Role must be admin or member.")
	}
	return nil
}

func hashPassword(password string) ([]byte, error) {
	if len(password) < minPasswordLength || len(password) > maxPasswordLength {
		return nil, apperror.Invalid("Use a password of 8 to 72 characters.")
	}
	return bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
}
