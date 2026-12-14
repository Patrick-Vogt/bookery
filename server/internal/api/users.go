package api

import (
	"net/http"
	"strconv"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, status(http.StatusNotFound, "Not found.")
	}
	return id, nil
}

func emailTaken(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: users.email") {
		return status(http.StatusConflict, "That email is already in use.")
	}
	return err
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request, _ user) error {
	rows, err := s.db.QueryContext(r.Context(), `SELECT id, name, email, role, kindle FROM users ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return err
	}
	defer rows.Close()
	users := []user{}
	for rows.Next() {
		var u user
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Role, &u.Kindle); err != nil {
			return err
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, users)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request, _ user) error {
	var a account
	if err := readJSON(w, r, &a); err != nil {
		return err
	}
	if err := a.validate(); err != nil {
		return err
	}
	hash, err := hashPassword(a.Password)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(r.Context(), `INSERT INTO users (name, email, password_hash, role, kindle) VALUES (?,?,?,?,?)`,
		a.Name, a.Email, hash, a.Role, a.Kindle)
	if err != nil {
		return emailTaken(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, user{id, a.Name, a.Email, a.Role, a.Kindle})
}

// updateUser lets an admin edit anyone. An empty password keeps the old one.
func (s *Server) updateUser(w http.ResponseWriter, r *http.Request, me user) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var a account
	if err := readJSON(w, r, &a); err != nil {
		return err
	}
	if err := a.validate(); err != nil {
		return err
	}
	// Admins cannot demote themselves, so there is always at least one.
	if id == me.ID && a.Role != roleAdmin {
		return badRequest("You can't remove your own admin role.")
	}
	var hash []byte
	if a.Password != "" {
		if hash, err = hashPassword(a.Password); err != nil {
			return err
		}
	}
	res, err := s.db.ExecContext(r.Context(), `UPDATE users SET name=?, email=?, role=?, kindle=?,
		password_hash=coalesce(?, password_hash) WHERE id=?`, a.Name, a.Email, a.Role, a.Kindle, hash, id)
	if err != nil {
		return emailTaken(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status(http.StatusNotFound, "Not found.")
	}
	if hash != nil && id != me.ID {
		if _, err := s.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE user_id = ?`, id); err != nil {
			return err
		}
	}
	return writeJSON(w, http.StatusOK, user{id, a.Name, a.Email, a.Role, a.Kindle})
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request, me user) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if id == me.ID {
		return badRequest("You can't delete your own account.")
	}
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM users WHERE id = ?`, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// updateMe changes your own name, Kindle address and, optionally, password.
func (s *Server) updateMe(w http.ResponseWriter, r *http.Request, me user) error {
	var in struct {
		Name, Kindle, Password, CurrentPassword string
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	a := account{Name: in.Name, Email: me.Email, Kindle: in.Kindle, Role: me.Role}
	if err := a.validate(); err != nil {
		return err
	}
	var hash []byte
	if in.Password != "" {
		var old []byte
		if err := s.db.QueryRowContext(r.Context(), `SELECT password_hash FROM users WHERE id = ?`, me.ID).Scan(&old); err != nil {
			return err
		}
		if bcrypt.CompareHashAndPassword(old, []byte(in.CurrentPassword)) != nil {
			return badRequest("Your current password is wrong.")
		}
		var err error
		if hash, err = hashPassword(in.Password); err != nil {
			return err
		}
	}
	if _, err := s.db.ExecContext(r.Context(), `UPDATE users SET name=?, kindle=?, password_hash=coalesce(?, password_hash) WHERE id=?`,
		a.Name, a.Kindle, hash, me.ID); err != nil {
		return err
	}
	if hash != nil {
		// Sign out other devices, then give this one a fresh session.
		if _, err := s.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE user_id = ?`, me.ID); err != nil {
			return err
		}
		if err := s.startSession(w, r, me.ID); err != nil {
			return err
		}
	}
	return writeJSON(w, http.StatusOK, user{me.ID, a.Name, me.Email, me.Role, a.Kindle})
}
