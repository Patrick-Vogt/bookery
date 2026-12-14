package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
)

// Library keeps book details in the database and the files in the data folder.
type Library struct {
	db      *sql.DB
	dataDir string
	tools   externalTools
	// conversionLock lets Calibre, which needs much memory, run one at a time.
	conversionLock sync.Mutex
}

// New prepares the data folder and returns a Library.
func New(db *sql.DB, dataDir string) (*Library, error) {
	for _, name := range []string{"books", "tmp"} {
		if err := os.MkdirAll(filepath.Join(dataDir, name), 0o750); err != nil {
			return nil, fmt.Errorf("create data folder: %w", err)
		}
	}
	return &Library{db: db, dataDir: dataDir, tools: findExternalTools()}, nil
}

func (l *Library) bookDir(bookID int64) string {
	return filepath.Join(l.dataDir, "books", strconv.FormatInt(bookID, 10))
}

// FilePath is where the book's file is stored.
func (l *Library) FilePath(book Book) string {
	return l.filePath(book.ID, book.Format)
}

func (l *Library) filePath(bookID int64, format string) string {
	return filepath.Join(l.bookDir(bookID), "book."+format)
}

// CoverPath is where the book's cover is stored, if it has one.
func (l *Library) CoverPath(bookID int64) string {
	return filepath.Join(l.bookDir(bookID), "cover.jpg")
}

// TempFile creates a file in the data folder, for example to receive an upload.
// The caller removes it.
func (l *Library) TempFile(pattern string) (*os.File, error) {
	return os.CreateTemp(filepath.Join(l.dataDir, "tmp"), pattern)
}

// Find returns one book as the given person sees it.
func (l *Library) Find(ctx context.Context, userID, bookID int64) (Book, error) {
	row := l.db.QueryRowContext(ctx,
		"SELECT "+bookColumns+" FROM books b WHERE b.id = ?", userID, userID, bookID)
	book, err := scanBook(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Book{}, apperror.NotFound()
	}
	return book, err
}

// Update replaces a book's editable details.
func (l *Library) Update(ctx context.Context, bookID int64, changes Changes) error {
	title := strings.TrimSpace(changes.Title)
	if title == "" {
		return apperror.Invalid("A book needs a title.")
	}
	_, err := l.db.ExecContext(ctx, `UPDATE books
		SET title = ?, author = ?, series = ?, series_index = ?, language = ?, description = ?
		WHERE id = ?`,
		title,
		strings.TrimSpace(changes.Author),
		strings.TrimSpace(changes.Series),
		changes.SeriesIndex,
		strings.TrimSpace(changes.Language),
		changes.Description,
		bookID)
	if err != nil {
		return fmt.Errorf("update book: %w", err)
	}
	return nil
}

// SetDescription replaces only the description.
func (l *Library) SetDescription(ctx context.Context, bookID int64, description string) error {
	_, err := l.db.ExecContext(ctx, `UPDATE books SET description = ? WHERE id = ?`, description, bookID)
	if err != nil {
		return fmt.Errorf("save description: %w", err)
	}
	return nil
}

// SetRead marks a book as read or unread for one person.
func (l *Library) SetRead(ctx context.Context, userID, bookID int64, isRead bool) error {
	query := `DELETE FROM reads WHERE user_id = ? AND book_id = ?`
	if isRead {
		query = `INSERT OR IGNORE INTO reads (user_id, book_id) VALUES (?, ?)`
	}
	_, err := l.db.ExecContext(ctx, query, userID, bookID)
	return err
}

// Delete removes a book for everyone, including its files.
func (l *Library) Delete(ctx context.Context, bookID int64) error {
	if _, err := l.db.ExecContext(ctx, `DELETE FROM books WHERE id = ?`, bookID); err != nil {
		return fmt.Errorf("delete book: %w", err)
	}
	return os.RemoveAll(l.bookDir(bookID))
}
