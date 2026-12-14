// Package database opens the SQLite database and owns its schema.
package database

import (
	"database/sql"
	_ "embed" // for the schema
	"fmt"
	"net/url"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

//go:embed schema.sql
var schema string

// Open opens the database at path, creating it and its tables if needed.
func Open(path string) (*sql.DB, error) {
	options := url.Values{}
	options.Add("_pragma", "foreign_keys(1)")
	options.Add("_pragma", "journal_mode(WAL)")
	options.Add("_pragma", "busy_timeout(5000)")
	options.Set("_txlock", "immediate")
	dataSource := (&url.URL{Scheme: "file", Path: path, RawQuery: options.Encode()}).String()

	db, err := sql.Open("sqlite", dataSource)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return db, nil
}
