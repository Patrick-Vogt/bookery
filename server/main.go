// Bookery is a small self-hosted library that sends books to your Kindle.
package main

import (
	"cmp"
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

	"bookery/internal/api"
	"bookery/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("bookery stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := api.Config{
		DataDir:   cmp.Or(os.Getenv("BOOKERY_DATA_DIR"), "data"),
		ImportDir: os.Getenv("BOOKERY_IMPORT_DIR"),
		WebDir:    cmp.Or(os.Getenv("BOOKERY_WEB_DIR"), "../web/out"),
	}
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return fmt.Errorf("create data folder: %w", err)
	}
	db, err := store.Open(filepath.Join(cfg.DataDir, "bookery.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	app, err := api.New(ctx, db, cfg)
	if err != nil {
		return err
	}
	defer app.Wait()

	// No write timeout: uploads and mail with large attachments take a while.
	srv := &http.Server{
		Addr:              cmp.Or(os.Getenv("BOOKERY_ADDR"), ":8080"),
		Handler:           app.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("listening", "addr", srv.Addr, "data", cfg.DataDir)

	select {
	case err := <-failed:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		stop()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
}
