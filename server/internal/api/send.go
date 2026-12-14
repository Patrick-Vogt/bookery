package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"bookery/internal/mail"
)

// Amazon's limit for a document sent by email.
const maxAttachment = 50 << 20

var errNoMail = status(http.StatusConflict, "Email isn't set up yet. An admin can add it in the mail settings.")

func (s *Server) mailConfig(ctx context.Context) (mail.Config, error) {
	var raw string
	var c mail.Config
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'mail'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return c, errNoMail
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal([]byte(raw), &c)
}

type mailSettings struct {
	mail.Config
	PasswordSet bool `json:"passwordSet"`
}

func (s *Server) getMail(w http.ResponseWriter, r *http.Request, _ user) error {
	c, err := s.mailConfig(r.Context())
	if errors.Is(err, errNoMail) {
		c = mail.Config{Port: 587, Security: "starttls"}
	} else if err != nil {
		return err
	}
	out := mailSettings{Config: c, PasswordSet: c.Password != ""}
	out.Password = "" // never leaves the server
	return writeJSON(w, http.StatusOK, out)
}

func (s *Server) putMail(w http.ResponseWriter, r *http.Request, _ user) error {
	var c mail.Config
	if err := readJSON(w, r, &c); err != nil {
		return err
	}
	c.Host, c.From = strings.TrimSpace(c.Host), strings.TrimSpace(c.From)
	switch {
	case c.Host == "" || c.Port < 1 || c.Port > 65535:
		return badRequest("Enter the mail server and port.")
	case c.Security != "starttls" && c.Security != "tls" && c.Security != "none":
		return badRequest("Security must be starttls, tls or none.")
	case !validAddress(c.From):
		return badRequest("Enter a valid sender address.")
	}
	if c.Password == "" && c.Username != "" {
		old, err := s.mailConfig(r.Context())
		if err != nil && !errors.Is(err, errNoMail) {
			return err
		}
		// Keeping the password for a new server would hand it to that server.
		if old.Host != c.Host || old.Username != c.Username {
			return badRequest("Enter the password for this mail account.")
		}
		c.Password = old.Password
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(r.Context(), `INSERT INTO settings VALUES ('mail', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, string(raw)); err != nil {
		return err
	}
	return s.getMail(w, r, user{})
}

func (s *Server) testMail(w http.ResponseWriter, r *http.Request, u user) error {
	c, err := s.mailConfig(r.Context())
	if err != nil {
		return err
	}
	err = s.send(r.Context(), c, mail.Message{To: u.Email, Subject: "Bookery test", Body: "Email from Bookery works."})
	if err != nil {
		return status(http.StatusBadGateway, "The test mail failed: "+err.Error())
	}
	return writeJSON(w, http.StatusOK, map[string]string{"sentTo": u.Email})
}

// fileName gives the attachment a readable name.
func fileName(b book) string {
	name := b.Title
	if b.Author != "" {
		name += " - " + b.Author
	}
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 120 {
		name = string(r[:120])
	}
	return name + "." + b.Format
}

func (s *Server) sendBook(w http.ResponseWriter, r *http.Request, u user) error {
	b, err := s.loadBook(r, u)
	if err != nil {
		return err
	}
	if u.Kindle == "" {
		return status(http.StatusConflict, "Add your Kindle address first.")
	}
	if b.Size > maxAttachment {
		return status(http.StatusRequestEntityTooLarge, "This book is over 50 MB, which is too large to email to a Kindle.")
	}
	c, err := s.mailConfig(r.Context())
	if err != nil {
		return err
	}
	sendErr := s.send(r.Context(), c, mail.Message{
		To: u.Kindle, Subject: b.Title, Body: "Sent from Bookery.",
		Attachment: s.bookFile(b.ID, b.Format), AttachmentName: fileName(b),
	})
	message := ""
	if sendErr != nil {
		message = sendErr.Error()
	}
	// Record the result even if the browser has gone away.
	ctx := context.WithoutCancel(r.Context())
	if _, err := s.db.ExecContext(ctx, `INSERT INTO sends (user_id, book_id, title, recipient, error, sent_at) VALUES (?,?,?,?,?,?)`,
		u.ID, b.ID, b.Title, u.Kindle, message, time.Now().Unix()); err != nil {
		return err
	}
	if sendErr != nil {
		return status(http.StatusBadGateway, "Sending failed: "+message)
	}
	return writeJSON(w, http.StatusOK, map[string]string{"sentTo": u.Kindle})
}

type sendRecord struct {
	BookID    *int64 `json:"bookId"`
	Title     string `json:"title"`
	Recipient string `json:"recipient"`
	Error     string `json:"error"`
	SentAt    int64  `json:"sentAt"`
}

func (s *Server) listSends(w http.ResponseWriter, r *http.Request, u user) error {
	rows, err := s.db.QueryContext(r.Context(), `SELECT book_id, title, recipient, error, sent_at FROM sends
		WHERE user_id = ? ORDER BY sent_at DESC, id DESC LIMIT 100`, u.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	sends := []sendRecord{}
	for rows.Next() {
		var x sendRecord
		if err := rows.Scan(&x.BookID, &x.Title, &x.Recipient, &x.Error, &x.SentAt); err != nil {
			return err
		}
		sends = append(sends, x)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, sends)
}
