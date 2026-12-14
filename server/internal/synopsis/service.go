package synopsis

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
	"github.com/Patrick-Vogt/bookery/server/internal/library"
	"github.com/Patrick-Vogt/bookery/server/internal/settings"
)

const settingsKey = "ai"

var errNotSetUp = apperror.New(apperror.KindConflict,
	"AI synopses aren't set up. An admin can add a provider under Settings.")

// ProviderError means the AI service failed. Its text may name the account, so
// only admins should see it.
type ProviderError struct{ Err error }

func (e *ProviderError) Error() string { return e.Err.Error() }

// Unwrap exposes the underlying error.
func (e *ProviderError) Unwrap() error { return e.Err }

// Service keeps the AI settings and writes synopses into the library.
type Service struct {
	client   Client
	settings *settings.Store
	library  *library.Library
}

// NewService returns a Service that reaches the providers through client.
func NewService(client Client, store *settings.Store, books *library.Library) *Service {
	return &Service{client: client, settings: store, library: books}
}

// Config returns the saved settings, or a zero Config if there are none.
func (s *Service) Config(ctx context.Context) (Config, error) {
	var config Config
	_, err := s.settings.Load(ctx, settingsKey, &config)
	return config, err
}

// complete checks what the admin entered and fills in the saved key.
func (s *Service) complete(ctx context.Context, config Config) (Config, error) {
	if config.Provider != ProviderAnthropic && config.Provider != ProviderOpenAI {
		return config, apperror.Invalid("Choose Anthropic or OpenAI.")
	}
	config.APIKey = strings.TrimSpace(config.APIKey)
	if config.APIKey != "" {
		return config, nil
	}
	saved, err := s.Config(ctx)
	if err != nil {
		return config, err
	}
	// One provider's key is never sent to the other.
	if saved.Provider != config.Provider || saved.APIKey == "" {
		return config, apperror.Invalid("Enter the API key for this provider.")
	}
	config.APIKey = saved.APIKey
	return config, nil
}

// Models lists the models that are available right now.
func (s *Service) Models(ctx context.Context, config Config) ([]Model, error) {
	config, err := s.complete(ctx, config)
	if err != nil {
		return nil, err
	}
	models, err := s.client.Models(ctx, config)
	if err != nil {
		slog.Warn("listing models failed", "provider", config.Provider, "error", err)
		return nil, apperror.New(apperror.KindUpstream,
			"Couldn't load the models. Check the API key and the server's connection.")
	}
	return models, nil
}

// Save stores the settings. Only a currently listed model is accepted.
func (s *Service) Save(ctx context.Context, config Config) error {
	config, err := s.complete(ctx, config)
	if err != nil {
		return err
	}
	models, err := s.Models(ctx, config)
	if err != nil {
		return err
	}
	for _, model := range models {
		if model.ID == config.Model {
			return s.settings.Save(ctx, settingsKey, config)
		}
	}
	return apperror.Invalid("Choose a model from the list.")
}

// Disable removes the settings, including the key.
func (s *Service) Disable(ctx context.Context) error {
	return s.settings.Delete(ctx, settingsKey)
}

// Write replaces a book's description with a new synopsis.
func (s *Service) Write(ctx context.Context, userID, bookID int64) error {
	book, err := s.library.Find(ctx, userID, bookID)
	if err != nil {
		return err
	}
	config, err := s.Config(ctx)
	if err != nil {
		return err
	}
	if config.APIKey == "" {
		return errNotSetUp
	}
	err = s.describe(ctx, config, book)
	if errors.Is(err, ErrUnknownBook) {
		return apperror.New(apperror.KindUnprocessable,
			"The model doesn't know this book, so nothing was changed. Check the title and author.")
	}
	return err
}

// WriteIfMissing describes a freshly uploaded book that has no description, if
// the admin turned that on. It only logs failures: they must not fail an upload.
func (s *Service) WriteIfMissing(ctx context.Context, book library.Book) {
	config, err := s.Config(ctx)
	if err != nil {
		slog.Warn("automatic synopsis skipped", "book", book.ID, "error", err)
		return
	}
	isWanted := config.IsAutomatic && config.APIKey != "" && book.Description == ""
	if !isWanted {
		return
	}
	if err := s.describe(ctx, config, book); err != nil {
		slog.Warn("automatic synopsis skipped", "book", book.ID, "error", err)
	}
}

func (s *Service) describe(ctx context.Context, config Config, book library.Book) error {
	text, err := s.client.Synopsis(ctx, config, BookDetails{
		Title:    book.Title,
		Author:   book.Author,
		Series:   book.Series,
		Language: book.Language,
	})
	if errors.Is(err, ErrUnknownBook) {
		return err
	}
	if err != nil {
		return &ProviderError{Err: err}
	}
	return s.library.SetDescription(ctx, book.ID, text)
}
