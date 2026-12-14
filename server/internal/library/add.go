package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Patrick-Vogt/bookery/server/internal/epub"
)

// MaxFileBytes is the largest book that can be added.
const MaxFileBytes = 200 << 20

// Reasons why Add refuses a file.
var (
	ErrDuplicate         = errors.New("this book is already in the library")
	ErrUnsupportedFormat = errors.New("only EPUB, PDF, MOBI, AZW, AZW3 and FB2 files can be added")
)

const (
	formatEPUB = "epub"
	formatPDF  = "pdf"
)

// incomingFile is a private working copy of a file that is being added.
type incomingFile struct {
	workDir   string
	path      string
	format    string // extension without the dot
	sizeBytes int64
	hash      string // SHA-256 of the file as it was handed in
}

// Add copies the file at sourcePath into the library, converting it to EPUB if
// needed. originalName is only used to guess details, never to build a path.
func (l *Library) Add(ctx context.Context, sourcePath, originalName string) (int64, error) {
	format := formatOf(originalName)
	if !isSupported(format) {
		return 0, ErrUnsupportedFormat
	}
	if isConvertible(format) && l.tools.ebookConvert == "" {
		return 0, fmt.Errorf("%s files need Calibre's ebook-convert on the server", strings.ToUpper(format))
	}

	workDir, err := os.MkdirTemp(filepath.Join(l.dataDir, "tmp"), "add-*")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(workDir)

	file, err := copyToWorkDir(sourcePath, workDir, format)
	if err != nil {
		return 0, err
	}
	// Checking before converting saves minutes for a book that is already there.
	isDuplicate, err := l.hasHash(ctx, file.hash)
	if err != nil {
		return 0, err
	}
	if isDuplicate {
		return 0, ErrDuplicate
	}
	if isConvertible(file.format) {
		if file, err = l.convertToEPUB(ctx, file); err != nil {
			return 0, err
		}
	}
	details, err := l.readDetails(ctx, file, originalName)
	if err != nil {
		return 0, err
	}
	return l.store(ctx, file, details)
}

func formatOf(fileName string) string {
	return strings.TrimPrefix(strings.ToLower(filepath.Ext(fileName)), ".")
}

func isSupported(format string) bool {
	return format == formatEPUB || format == formatPDF || isConvertible(format)
}

// copyToWorkDir copies the source and hashes it on the way.
func copyToWorkDir(sourcePath, workDir, format string) (incomingFile, error) {
	source, err := os.Open(sourcePath)
	if err != nil {
		return incomingFile{}, err
	}
	defer source.Close()

	// Calibre picks the input format by extension, so keep it.
	path := filepath.Join(workDir, "source."+format)
	copied, err := os.Create(path)
	if err != nil {
		return incomingFile{}, err
	}
	defer copied.Close()

	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(copied, hash), io.LimitReader(source, MaxFileBytes+1))
	if err != nil {
		return incomingFile{}, err
	}
	if size > MaxFileBytes {
		return incomingFile{}, fmt.Errorf("file is larger than %d MB", MaxFileBytes>>20)
	}
	file := incomingFile{
		workDir:   workDir,
		path:      path,
		format:    format,
		sizeBytes: size,
		hash:      hex.EncodeToString(hash.Sum(nil)),
	}
	return file, copied.Close()
}

func (l *Library) hasHash(ctx context.Context, hash string) (bool, error) {
	var exists bool
	err := l.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM books WHERE hash = ?)`, hash).Scan(&exists)
	return exists, err
}

// readDetails reads what the file says about itself and fills gaps from its name.
func (l *Library) readDetails(ctx context.Context, file incomingFile, originalName string) (epub.Metadata, error) {
	var details epub.Metadata
	switch file.format {
	case formatEPUB:
		var err error
		if details, err = epub.Read(file.path); err != nil {
			return details, err
		}
	case formatPDF:
		if err := checkPDF(file.path); err != nil {
			return details, err
		}
		details.Cover = l.renderPDFCover(ctx, file)
	}
	if details.Title == "" {
		author, title := splitFileName(originalName)
		details.Title = title
		if details.Author == "" {
			details.Author = author
		}
	}
	return details, nil
}

// splitFileName understands names like "Author - Title.ext".
func splitFileName(fileName string) (author, title string) {
	stem := strings.TrimSuffix(filepath.Base(fileName), filepath.Ext(fileName))
	if author, title, found := strings.Cut(stem, " - "); found {
		return author, title
	}
	return "", stem
}

func checkPDF(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	const signature = "%PDF-"
	header := make([]byte, len(signature))
	if _, err := io.ReadFull(file, header); err != nil || string(header) != signature {
		return errors.New("not a valid PDF")
	}
	return nil
}

// store saves the row, then the file and cover. It undoes all of it on failure.
func (l *Library) store(ctx context.Context, file incomingFile, details epub.Metadata) (int64, error) {
	bookID, err := l.insert(ctx, file, details)
	if err != nil {
		return 0, err
	}
	if err := l.storeFiles(ctx, bookID, file, details.Cover); err != nil {
		// Clean up even if ctx is already cancelled.
		if deleteErr := l.Delete(context.WithoutCancel(ctx), bookID); deleteErr != nil {
			slog.Error("could not remove a half added book", "book", bookID, "error", deleteErr)
		}
		return 0, err
	}
	return bookID, nil
}

func (l *Library) insert(ctx context.Context, file incomingFile, details epub.Metadata) (int64, error) {
	result, err := l.db.ExecContext(ctx, `INSERT INTO books
		(title, author, series, series_index, language, description, format, size, hash, added_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(hash) DO NOTHING`,
		details.Title, details.Author, details.Series, details.SeriesIndex, details.Language, details.Description,
		file.format, file.sizeBytes, file.hash, time.Now().Unix())
	if err != nil {
		return 0, fmt.Errorf("save book: %w", err)
	}
	// Another request may have added the same file in the meantime.
	if rows, err := result.RowsAffected(); err != nil {
		return 0, err
	} else if rows == 0 {
		return 0, ErrDuplicate
	}
	return result.LastInsertId()
}

func (l *Library) storeFiles(ctx context.Context, bookID int64, file incomingFile, cover []byte) error {
	if err := os.MkdirAll(l.bookDir(bookID), 0o750); err != nil {
		return err
	}
	if err := os.Rename(file.path, l.filePath(bookID, file.format)); err != nil {
		return err
	}
	if cover == nil {
		return nil
	}
	color, err := writeCover(l.CoverPath(bookID), cover)
	if err != nil {
		// A book with a broken cover is still a book.
		slog.Warn("cover skipped", "book", bookID, "error", err)
		return nil
	}
	return l.markCover(ctx, bookID, color)
}
