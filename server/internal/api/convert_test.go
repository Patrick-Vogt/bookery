package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"bookery/internal/store"
)

// Runs against the real programs and is skipped where they are missing.
func TestConversionAndPDFCover(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, err := New(context.Background(), db, Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T, file, format string) {
		t.Helper()
		id, err := s.addBook(context.Background(), file, filepath.Base(file))
		if err != nil {
			t.Fatal(err)
		}
		var got string
		var cover bool
		if err := db.QueryRow(`SELECT format, has_cover FROM books WHERE id = ?`, id).Scan(&got, &cover); err != nil {
			t.Fatal(err)
		}
		if got != format || !cover {
			t.Fatalf("format %q, cover %v", got, cover)
		}
		if _, err := os.Stat(s.bookFile(id, format)); err != nil {
			t.Fatal(err)
		}
	}
	for _, ext := range []string{"mobi", "azw3", "fb2"} {
		t.Run(ext, func(t *testing.T) {
			if s.tools.ebookConvert == "" {
				t.Skip("ebook-convert not installed")
			}
			src := filepath.Join(t.TempDir(), "in.epub")
			if err := os.WriteFile(src, testEPUB(t, "Convert "+ext, "A Writer"), 0o600); err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(t.TempDir(), "book."+ext)
			if err := run(context.Background(), 300e9, s.tools.ebookConvert, src, out); err != nil {
				t.Fatal(err)
			}
			check(t, out, "epub")
		})
	}
	t.Run("pdf", func(t *testing.T) {
		if s.tools.pdftoppm == "" {
			t.Skip("pdftoppm not installed")
		}
		file := filepath.Join(t.TempDir(), "Author - Paper.pdf")
		if err := os.WriteFile(file, []byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 300]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		check(t, file, "pdf")
	})
}
