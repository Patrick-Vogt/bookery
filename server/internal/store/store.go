// Package store opens the SQLite database and owns its schema.
package store

import (
	"database/sql"
	"fmt"
	"net/url"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	email TEXT NOT NULL UNIQUE COLLATE NOCASE,
	password_hash BLOB NOT NULL,
	role TEXT NOT NULL CHECK (role IN ('admin','member')),
	kindle TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS sessions (
	token_hash BLOB PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
	expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS books (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	author TEXT NOT NULL DEFAULT '',
	series TEXT NOT NULL DEFAULT '',
	series_index REAL NOT NULL DEFAULT 0,
	language TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	format TEXT NOT NULL,
	size INTEGER NOT NULL,
	hash TEXT NOT NULL UNIQUE,
	color TEXT NOT NULL DEFAULT '#6b7280',
	has_cover INTEGER NOT NULL DEFAULT 0,
	added_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS reads (
	user_id INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
	book_id INTEGER NOT NULL REFERENCES books ON DELETE CASCADE,
	PRIMARY KEY (user_id, book_id)
);
CREATE TABLE IF NOT EXISTS sends (
	id INTEGER PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
	book_id INTEGER REFERENCES books ON DELETE SET NULL,
	title TEXT NOT NULL,
	recipient TEXT NOT NULL,
	error TEXT NOT NULL DEFAULT '',
	sent_at INTEGER NOT NULL
);
CREATE VIRTUAL TABLE IF NOT EXISTS books_fts USING fts5(
	title, author, series, content='books', content_rowid='id',
	tokenize='unicode61 remove_diacritics 2'
);
CREATE TRIGGER IF NOT EXISTS books_ai AFTER INSERT ON books BEGIN
	INSERT INTO books_fts(rowid, title, author, series) VALUES (new.id, new.title, new.author, new.series);
END;
CREATE TRIGGER IF NOT EXISTS books_ad AFTER DELETE ON books BEGIN
	INSERT INTO books_fts(books_fts, rowid, title, author, series) VALUES ('delete', old.id, old.title, old.author, old.series);
END;
CREATE TRIGGER IF NOT EXISTS books_au AFTER UPDATE ON books BEGIN
	INSERT INTO books_fts(books_fts, rowid, title, author, series) VALUES ('delete', old.id, old.title, old.author, old.series);
	INSERT INTO books_fts(rowid, title, author, series) VALUES (new.id, new.title, new.author, new.series);
END;
`

// Open opens (and creates if needed) the database at path.
func Open(path string) (*sql.DB, error) {
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Set("_txlock", "immediate")
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}).String()

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return db, nil
}
