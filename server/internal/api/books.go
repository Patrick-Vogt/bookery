package api

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

type book struct {
	ID          int64   `json:"id"`
	Title       string  `json:"title"`
	Author      string  `json:"author"`
	Series      string  `json:"series"`
	SeriesIndex float64 `json:"seriesIndex"`
	Language    string  `json:"language"`
	Description string  `json:"description"`
	Format      string  `json:"format"`
	Size        int64   `json:"size"`
	Color       string  `json:"color"`
	HasCover    bool    `json:"hasCover"`
	AddedAt     int64   `json:"addedAt"`
	Read        bool    `json:"read"`
	LastSentAt  int64   `json:"lastSentAt"` // 0 if you never sent it
}

// bookColumns takes the current user's id twice.
const bookColumns = `b.id, b.title, b.author, b.series, b.series_index, b.language, b.description,
	b.format, b.size, b.color, b.has_cover, b.added_at,
	EXISTS (SELECT 1 FROM reads r WHERE r.book_id = b.id AND r.user_id = ?),
	coalesce((SELECT max(sent_at) FROM sends s WHERE s.book_id = b.id AND s.user_id = ? AND s.error = ''), 0)`

func scanBook(row interface{ Scan(...any) error }) (b book, err error) {
	err = row.Scan(&b.ID, &b.Title, &b.Author, &b.Series, &b.SeriesIndex, &b.Language, &b.Description,
		&b.Format, &b.Size, &b.Color, &b.HasCover, &b.AddedAt, &b.Read, &b.LastSentAt)
	return b, err
}

// matchQuery turns what someone typed into a safe FTS5 prefix query.
func matchQuery(q string) string {
	words := strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	for i, w := range words {
		words[i] = `"` + w + `"*`
	}
	return strings.Join(words, " ")
}

var sorts = map[string]string{
	"":       "b.added_at DESC, b.id DESC",
	"added":  "b.added_at DESC, b.id DESC",
	"title":  "b.title COLLATE NOCASE, b.id",
	"author": "b.author COLLATE NOCASE, b.series, b.series_index, b.title COLLATE NOCASE",
}

func (s *Server) listBooks(w http.ResponseWriter, r *http.Request, u user) error {
	q := r.URL.Query()
	order, ok := sorts[q.Get("sort")]
	if !ok {
		return badRequest("Sort by added, title or author.")
	}
	where, args := []string{"1"}, []any{u.ID, u.ID}
	if match := matchQuery(q.Get("q")); match != "" {
		where, args = append(where, "b.id IN (SELECT rowid FROM books_fts WHERE books_fts MATCH ?)"), append(args, match)
	} else if strings.TrimSpace(q.Get("q")) != "" {
		where = append(where, "0") // only punctuation: nothing matches
	}
	for _, field := range []string{"author", "language"} {
		if v := q.Get(field); v != "" {
			where, args = append(where, "b."+field+" = ?"), append(args, v)
		}
	}
	if v := q.Get("read"); v == "true" || v == "false" {
		not := ""
		if v == "false" {
			not = "NOT "
		}
		where = append(where, not+"EXISTS (SELECT 1 FROM reads r WHERE r.book_id = b.id AND r.user_id = ?)")
		args = append(args, u.ID)
	}

	// Only fixed strings are concatenated; every value is a parameter.
	rows, err := s.db.QueryContext(r.Context(),
		"SELECT "+bookColumns+" FROM books b WHERE "+strings.Join(where, " AND ")+" ORDER BY "+order, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	books := []book{}
	for rows.Next() {
		b, err := scanBook(rows)
		if err != nil {
			return err
		}
		books = append(books, b)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, books)
}

func (s *Server) loadBook(r *http.Request, u user) (book, error) {
	id, err := pathID(r)
	if err != nil {
		return book{}, err
	}
	return scanBook(s.db.QueryRowContext(r.Context(), "SELECT "+bookColumns+" FROM books b WHERE b.id = ?", u.ID, u.ID, id))
}

func (s *Server) getBook(w http.ResponseWriter, r *http.Request, u user) error {
	b, err := s.loadBook(r, u)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, b)
}

// uploadBook takes one file per request, so the client can show progress.
func (s *Server) uploadBook(w http.ResponseWriter, r *http.Request, u user) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBookSize+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		return badRequest("Upload a file as multipart/form-data.")
	}
	part, err := mr.NextPart()
	if err != nil || part.FormName() != "file" || part.FileName() == "" {
		return badRequest(`Send the book in a field called "file".`)
	}

	tmp, err := os.CreateTemp(filepath.Join(s.dataDir, "tmp"), "upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := io.Copy(tmp, part); err != nil {
		return badRequest("The upload failed or the file is too large.")
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	id, err := s.addBook(r.Context(), tmp.Name(), part.FileName())
	switch {
	case errors.Is(err, errDuplicate):
		return status(http.StatusConflict, "This book is already in the library.")
	case errors.Is(err, errFormat):
		return badRequest("Only EPUB, PDF, MOBI, AZW, AZW3 and FB2 files can be added.")
	case err != nil:
		return status(http.StatusUnprocessableEntity, "Couldn't read this file: "+err.Error())
	}
	b, err := scanBook(s.db.QueryRowContext(r.Context(), "SELECT "+bookColumns+" FROM books b WHERE b.id = ?", u.ID, u.ID, id))
	if err != nil {
		return err
	}
	// The dashboard asks for this only for small batches, never for bulk adds.
	if r.URL.Query().Get("synopsis") == "auto" {
		b = s.autoDescribe(r.Context(), b)
	}
	return writeJSON(w, http.StatusCreated, b)
}

func (s *Server) updateBook(w http.ResponseWriter, r *http.Request, u user) error {
	b, err := s.loadBook(r, u)
	if err != nil {
		return err
	}
	// Decoding over the current values means omitted fields stay as they are.
	in := b
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Title = strings.TrimSpace(in.Title); in.Title == "" {
		return badRequest("A book needs a title.")
	}
	if _, err := s.db.ExecContext(r.Context(), `UPDATE books SET title=?, author=?, series=?, series_index=?, language=?, description=? WHERE id=?`,
		in.Title, strings.TrimSpace(in.Author), strings.TrimSpace(in.Series), in.SeriesIndex, strings.TrimSpace(in.Language), in.Description, b.ID); err != nil {
		return err
	}
	return s.getBook(w, r, u)
}

func (s *Server) deleteBook(w http.ResponseWriter, r *http.Request, u user) error {
	b, err := s.loadBook(r, u)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM books WHERE id = ?`, b.ID); err != nil {
		return err
	}
	if err := os.RemoveAll(s.bookDir(b.ID)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) getCover(w http.ResponseWriter, r *http.Request, u user) error {
	b, err := s.loadBook(r, u)
	if err != nil {
		return err
	}
	if !b.HasCover {
		return status(http.StatusNotFound, "This book has no cover.")
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeFile(w, r, filepath.Join(s.bookDir(b.ID), "cover.jpg"))
	return nil
}

// putCover takes the image itself as the request body.
func (s *Server) putCover(w http.ResponseWriter, r *http.Request, u user) error {
	b, err := s.loadBook(r, u)
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 20<<20))
	if err != nil {
		return badRequest("The image is larger than 20 MB.")
	}
	color, err := saveCover(filepath.Join(s.bookDir(b.ID), "cover.jpg"), raw)
	if err != nil {
		return badRequest("Use a JPEG, PNG, GIF or WebP image.")
	}
	if _, err := s.db.ExecContext(r.Context(), `UPDATE books SET has_cover = 1, color = ? WHERE id = ?`, color, b.ID); err != nil {
		return err
	}
	return s.getBook(w, r, u)
}

func (s *Server) setRead(w http.ResponseWriter, r *http.Request, u user) error {
	b, err := s.loadBook(r, u)
	if err != nil {
		return err
	}
	var in struct{ Read bool }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	query := `DELETE FROM reads WHERE user_id = ? AND book_id = ?`
	if in.Read {
		query = `INSERT OR IGNORE INTO reads (user_id, book_id) VALUES (?, ?)`
	}
	if _, err := s.db.ExecContext(r.Context(), query, u.ID, b.ID); err != nil {
		return err
	}
	return s.getBook(w, r, u)
}

func (s *Server) getImport(w http.ResponseWriter, _ *http.Request, _ user) error {
	return writeJSON(w, http.StatusOK, s.imports.snapshot())
}

func (s *Server) postImport(w http.ResponseWriter, _ *http.Request, _ user) error {
	if s.imports.snapshot().Folder == "" {
		return badRequest("Set BOOKERY_IMPORT_DIR on the server to use folder import.")
	}
	// The job outlives this request, so it uses the server's context.
	if err := s.startImport(s.ctx); err != nil {
		return status(http.StatusConflict, err.Error())
	}
	return writeJSON(w, http.StatusAccepted, s.imports.snapshot())
}
