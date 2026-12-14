// Package delivery sends books to people's Kindles by email and keeps a history.
package delivery

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/Patrick-Vogt/bookery/server/internal/account"
	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
	"github.com/Patrick-Vogt/bookery/server/internal/library"
	"github.com/Patrick-Vogt/bookery/server/internal/mail"
	"github.com/Patrick-Vogt/bookery/server/internal/settings"
)

const (
	mailSettingsKey = "mail"
	// Amazon's limit for a document sent by email.
	maxAttachmentBytes = 50 << 20
	maxFileNameRunes   = 120
	historyLength      = 100
	defaultMailPort    = 587
)

var errNoMailSettings = apperror.New(apperror.KindConflict,
	"Email isn't set up yet. An admin can add it in the mail settings.")

// Transport delivers one email. In the app it is mail.Send.
type Transport func(context.Context, mail.Config, mail.Message) error

// Record is one entry of a person's send history.
type Record struct {
	BookID    *int64 `json:"bookId"` // nil once the book was deleted
	Title     string `json:"title"`
	Recipient string `json:"recipient"`
	Error     string `json:"error"` // empty if the mail server accepted it
	SentAt    int64  `json:"sentAt"`
}

// Service sends books.
type Service struct {
	db       *sql.DB
	library  *library.Library
	settings *settings.Store
	send     Transport
}

// NewService returns a Service that delivers through send.
func NewService(db *sql.DB, books *library.Library, store *settings.Store, send Transport) *Service {
	return &Service{db: db, library: books, settings: store, send: send}
}

// MailSettings returns the saved mail account, or sensible defaults.
func (s *Service) MailSettings(ctx context.Context) (mail.Config, error) {
	config := mail.Config{Port: defaultMailPort, Security: mail.SecurityStartTLS}
	_, err := s.settings.Load(ctx, mailSettingsKey, &config)
	return config, err
}

// SaveMailSettings stores the mail account. An empty password keeps the saved
// one, but only for the same server and user.
func (s *Service) SaveMailSettings(ctx context.Context, config mail.Config) error {
	config.Host = strings.TrimSpace(config.Host)
	config.From = strings.TrimSpace(config.From)

	isKnownSecurity := config.Security == mail.SecurityStartTLS ||
		config.Security == mail.SecurityTLS ||
		config.Security == mail.SecurityNone
	switch {
	case config.Host == "" || config.Port < 1 || config.Port > 65535:
		return apperror.Invalid("Enter the mail server and port.")
	case !isKnownSecurity:
		return apperror.Invalid("Security must be starttls, tls or none.")
	case !account.IsEmailAddress(config.From):
		return apperror.Invalid("Enter a valid sender address.")
	}

	if config.Password == "" && config.Username != "" {
		saved, err := s.MailSettings(ctx)
		if err != nil {
			return err
		}
		// Keeping the password for another server would hand it to that server.
		if saved.Host != config.Host || saved.Username != config.Username {
			return apperror.Invalid("Enter the password for this mail account.")
		}
		config.Password = saved.Password
	}
	return s.settings.Save(ctx, mailSettingsKey, config)
}

// configured returns the mail account, or an error if there is none.
func (s *Service) configured(ctx context.Context) (mail.Config, error) {
	var config mail.Config
	found, err := s.settings.Load(ctx, mailSettingsKey, &config)
	if err == nil && !found {
		err = errNoMailSettings
	}
	return config, err
}

// SendTest mails a short message to check the settings.
func (s *Service) SendTest(ctx context.Context, address string) error {
	config, err := s.configured(ctx)
	if err != nil {
		return err
	}
	message := mail.Message{To: address, Subject: "Bookery test", Body: "Email from Bookery works."}
	if err := s.send(ctx, config, message); err != nil {
		return apperror.New(apperror.KindUpstream, "The test mail failed: "+err.Error())
	}
	return nil
}

// SendBook mails a book to the user's Kindle and records the result.
func (s *Service) SendBook(ctx context.Context, user account.User, bookID int64) error {
	book, err := s.library.Find(ctx, user.ID, bookID)
	if err != nil {
		return err
	}
	if user.KindleAddress == "" {
		return apperror.New(apperror.KindConflict, "Add your Kindle address first.")
	}
	if book.SizeBytes > maxAttachmentBytes {
		return apperror.New(apperror.KindTooLarge,
			"This book is over 50 MB, which is too large to email to a Kindle.")
	}
	config, err := s.configured(ctx)
	if err != nil {
		return err
	}

	sendErr := s.send(ctx, config, mail.Message{
		To:             user.KindleAddress,
		Subject:        book.Title,
		Body:           "Sent from Bookery.",
		Attachment:     s.library.FilePath(book),
		AttachmentName: attachmentName(book),
	})
	// Record the result even if the browser has gone away.
	if err := s.record(context.WithoutCancel(ctx), user, book, sendErr); err != nil {
		return err
	}
	if sendErr != nil {
		return apperror.New(apperror.KindUpstream, "Sending failed: "+sendErr.Error())
	}
	return nil
}

func (s *Service) record(ctx context.Context, user account.User, book library.Book, sendErr error) error {
	failure := ""
	if sendErr != nil {
		failure = sendErr.Error()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sends (user_id, book_id, title, recipient, error, sent_at) VALUES (?, ?, ?, ?, ?, ?)`,
		user.ID, book.ID, book.Title, user.KindleAddress, failure, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("record send: %w", err)
	}
	return nil
}

// History returns a person's latest sends, newest first.
func (s *Service) History(ctx context.Context, userID int64) ([]Record, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT book_id, title, recipient, error, sent_at FROM sends
		WHERE user_id = ? ORDER BY sent_at DESC, id DESC LIMIT ?`, userID, historyLength)
	if err != nil {
		return nil, fmt.Errorf("list sends: %w", err)
	}
	defer rows.Close()

	history := []Record{}
	for rows.Next() {
		var record Record
		if err := rows.Scan(&record.BookID, &record.Title, &record.Recipient, &record.Error, &record.SentAt); err != nil {
			return nil, fmt.Errorf("read send: %w", err)
		}
		history = append(history, record)
	}
	return history, rows.Err()
}

// attachmentName gives the file a readable, safe name.
func attachmentName(book library.Book) string {
	name := book.Title
	if book.Author != "" {
		name += " - " + book.Author
	}
	name = strings.Map(func(r rune) rune {
		isControlCharacter := r < 32
		if isControlCharacter || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, name)
	if runes := []rune(name); len(runes) > maxFileNameRunes {
		name = string(runes[:maxFileNameRunes])
	}
	return name + "." + book.Format
}
