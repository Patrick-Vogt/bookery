// Command bookery serves a small self-hosted library that sends books to your Kindle.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Patrick-Vogt/bookery/server/internal/account"
	"github.com/Patrick-Vogt/bookery/server/internal/config"
	"github.com/Patrick-Vogt/bookery/server/internal/database"
	"github.com/Patrick-Vogt/bookery/server/internal/delivery"
	"github.com/Patrick-Vogt/bookery/server/internal/httpapi"
	"github.com/Patrick-Vogt/bookery/server/internal/library"
	"github.com/Patrick-Vogt/bookery/server/internal/mail"
	"github.com/Patrick-Vogt/bookery/server/internal/settings"
	"github.com/Patrick-Vogt/bookery/server/internal/synopsis"
)

const (
	readHeaderTimeout = 10 * time.Second
	idleTimeout       = 2 * time.Minute
	shutdownTimeout   = 15 * time.Second
)

func main() {
	if err := run(); err != nil {
		slog.Error("bookery stopped", "error", err)
		os.Exit(1)
	}
}

// run builds every service by hand and serves until the process is told to stop.
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := config.FromEnvironment()
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return fmt.Errorf("create data folder: %w", err)
	}
	db, err := database.Open(filepath.Join(cfg.DataDir, "bookery.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	books, err := library.New(db, cfg.DataDir)
	if err != nil {
		return err
	}
	settingsStore := settings.NewStore(db)
	importer := library.NewImporter(books, cfg.ImportDir)
	defer importer.Wait()

	api := httpapi.New(ctx, httpapi.Services{
		Accounts: account.NewService(db),
		Library:  books,
		Importer: importer,
		Delivery: delivery.NewService(db, books, settingsStore, mail.Send),
		Synopses: synopsis.NewService(synopsis.Client{}, settingsStore, books),
	}, cfg.WebDir)

	// There is no write timeout: uploads and large email attachments take a while.
	server := &http.Server{
		Addr:              cfg.Address,
		Handler:           api.Handler(),
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
	}
	serveError := make(chan error, 1)
	go func() { serveError <- server.ListenAndServe() }()
	slog.Info("listening", "address", cfg.Address, "data", cfg.DataDir)

	select {
	case err := <-serveError:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		stop() // a second signal ends the process immediately
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}
