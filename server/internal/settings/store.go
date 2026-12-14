// Package settings keeps the admin's settings as JSON documents in the database.
package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Store reads and writes settings by key.
type Store struct {
	db *sql.DB
}

// NewStore returns a Store on db.
func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

// Load fills value with the setting saved under key.
// It reports false, and leaves value alone, if nothing was saved.
func (s *Store) Load(ctx context.Context, key string, value any) (bool, error) {
	var document string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&document)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load %s settings: %w", key, err)
	}
	if err := json.Unmarshal([]byte(document), value); err != nil {
		return false, fmt.Errorf("decode %s settings: %w", key, err)
	}
	return true, nil
}

// Save replaces the setting under key.
func (s *Store) Save(ctx context.Context, key string, value any) error {
	document, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode %s settings: %w", key, err)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, string(document))
	if err != nil {
		return fmt.Errorf("save %s settings: %w", key, err)
	}
	return nil
}

// Delete removes the setting under key.
func (s *Store) Delete(ctx context.Context, key string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key); err != nil {
		return fmt.Errorf("delete %s settings: %w", key, err)
	}
	return nil
}
