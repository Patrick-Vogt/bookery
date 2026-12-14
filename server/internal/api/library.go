package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"bookery/internal/epub"
)

const maxBookSize = 200 << 20

var (
	errDuplicate = errors.New("this book is already in the library")
	errFormat    = errors.New("only EPUB, PDF, MOBI, AZW, AZW3 and FB2 files can be added")
)

func (s *Server) bookDir(id int64) string {
	return filepath.Join(s.dataDir, "books", strconv.FormatInt(id, 10))
}

func (s *Server) bookFile(id int64, format string) string {
	return filepath.Join(s.bookDir(id), "book."+format)
}

// addBook copies src into the library, converting it to EPUB if needed. name is
// the original file name; it is used to guess metadata, never to build a path.
func (s *Server) addBook(ctx context.Context, src, name string) (id int64, err error) {
	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	if format != "epub" && format != "pdf" && !convertible[format] {
		return 0, errFormat
	}
	if convertible[format] && s.tools.ebookConvert == "" {
		return 0, fmt.Errorf("%s files need Calibre's ebook-convert on the server", strings.ToUpper(format))
	}

	work, err := os.MkdirTemp(filepath.Join(s.dataDir, "tmp"), "add-*")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(work)

	// Calibre picks the input format by extension.
	file := filepath.Join(work, "source."+format)
	size, hash, err := copyHashed(file, src)
	if err != nil {
		return 0, err
	}
	// The hash is of what was added, so duplicates are found before converting.
	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM books WHERE hash = ?)`, hash).Scan(&exists); err != nil {
		return 0, err
	}
	if exists {
		return 0, errDuplicate
	}

	if convertible[format] {
		converted := filepath.Join(work, "converted.epub")
		if err := s.convert(ctx, file, converted); err != nil {
			return 0, err
		}
		info, err := os.Stat(converted)
		if err != nil {
			return 0, err
		}
		file, format, size = converted, "epub", info.Size()
	}

	var meta epub.Meta
	switch format {
	case "epub":
		if meta, err = epub.Read(file); err != nil {
			return 0, err
		}
	case "pdf":
		if err := checkPDF(file); err != nil {
			return 0, err
		}
		meta.Cover = s.pdfCover(ctx, file, work)
	}
	// Fall back to an "Author - Title.ext" file name.
	stem := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	if meta.Title == "" {
		if author, title, ok := strings.Cut(stem, " - "); ok {
			meta.Title = title
			if meta.Author == "" {
				meta.Author = author
			}
		} else {
			meta.Title = stem
		}
	}

	res, err := s.db.ExecContext(ctx, `INSERT INTO books
		(title, author, series, series_index, language, description, format, size, hash, added_at)
		VALUES (?,?,?,?,?,?,?,?,?,?) ON CONFLICT(hash) DO NOTHING`,
		meta.Title, meta.Author, meta.Series, meta.SeriesIndex, meta.Language, meta.Description,
		format, size, hash, time.Now().Unix())
	if err != nil {
		return 0, fmt.Errorf("save book: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, errDuplicate
	}
	if id, err = res.LastInsertId(); err != nil {
		return 0, err
	}
	bookID := id // "return 0, err" overwrites id before the cleanup runs
	defer func() {
		if err != nil {
			os.RemoveAll(s.bookDir(bookID))
			s.db.Exec(`DELETE FROM books WHERE id = ?`, bookID)
		}
	}()

	if err := os.MkdirAll(s.bookDir(id), 0o750); err != nil {
		return 0, err
	}
	if err := os.Rename(file, s.bookFile(id, format)); err != nil {
		return 0, err
	}
	if meta.Cover != nil {
		color, cerr := saveCover(filepath.Join(s.bookDir(id), "cover.jpg"), meta.Cover)
		if cerr != nil {
			slog.Warn("cover skipped", "file", name, "error", cerr)
		} else if _, err := s.db.ExecContext(ctx, `UPDATE books SET has_cover = 1, color = ? WHERE id = ?`, color, id); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// copyHashed copies src to dst and returns its size and SHA-256.
func copyHashed(dst, src string) (int64, string, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, "", err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return 0, "", err
	}
	defer out.Close()
	sum := sha256.New()
	size, err := io.Copy(io.MultiWriter(out, sum), io.LimitReader(in, maxBookSize+1))
	if err != nil {
		return 0, "", err
	}
	if size > maxBookSize {
		return 0, "", fmt.Errorf("file is larger than %d MB", maxBookSize>>20)
	}
	return size, hex.EncodeToString(sum.Sum(nil)), out.Close()
}

func checkPDF(name string) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, 5)
	if _, err := io.ReadFull(f, head); err != nil || string(head) != "%PDF-" {
		return errors.New("not a valid PDF")
	}
	return nil
}

type importResult struct {
	File   string `json:"file"`
	Status string `json:"status"` // added, duplicate or failed
	Error  string `json:"error,omitempty"`
}

type importState struct {
	Folder  string         `json:"folder"`
	Running bool           `json:"running"`
	Total   int            `json:"total"`
	Done    int            `json:"done"`
	Results []importResult `json:"results"`
}

type importer struct {
	mu    sync.Mutex
	state importState
	wg    sync.WaitGroup
}

func (i *importer) snapshot() importState {
	i.mu.Lock()
	defer i.mu.Unlock()
	st := i.state
	st.Results = append([]importResult{}, i.state.Results...)
	return st
}

// startImport scans the import folder and adds books in the background.
// Source files are left where they are; a second run reports duplicates.
func (s *Server) startImport(ctx context.Context) error {
	im := &s.imports
	im.mu.Lock()
	defer im.mu.Unlock()
	if im.state.Running {
		return errors.New("an import is already running")
	}

	var files []string
	err := filepath.WalkDir(im.state.Folder, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(d.Name(), ".") && p != im.state.Folder {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext = strings.TrimPrefix(ext, "."); d.Type().IsRegular() && (ext == "epub" || ext == "pdf" || convertible[ext]) {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("read import folder: %w", err)
	}

	im.state = importState{Folder: im.state.Folder, Running: true, Total: len(files)}
	im.wg.Go(func() {
		for _, p := range files {
			if ctx.Err() != nil {
				break
			}
			rel, _ := filepath.Rel(im.state.Folder, p)
			res := importResult{File: rel, Status: "added"}
			if _, err := s.addBook(ctx, p, filepath.Base(p)); errors.Is(err, errDuplicate) {
				res.Status = "duplicate"
			} else if err != nil {
				res.Status, res.Error = "failed", err.Error()
			}
			im.mu.Lock()
			im.state.Done++
			im.state.Results = append(im.state.Results, res)
			im.mu.Unlock()
		}
		im.mu.Lock()
		im.state.Running = false
		im.mu.Unlock()
	})
	return nil
}
