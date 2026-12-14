package library

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Patrick-Vogt/bookery/server/internal/database"
	"github.com/Patrick-Vogt/bookery/server/internal/epubtest"
)

// Runs against the real programs and is skipped where they are missing.
func TestAdd_ConversionAndPDFCover(t *testing.T) {
	dataDir := t.TempDir()
	db, err := database.Open(filepath.Join(dataDir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	books, err := New(db, dataDir)
	if err != nil {
		t.Fatal(err)
	}

	assertAdded := func(t *testing.T, path, expectedFormat string) {
		t.Helper()
		bookID, err := books.Add(context.Background(), path, filepath.Base(path))
		if err != nil {
			t.Fatal(err)
		}
		book, err := books.Find(context.Background(), 0, bookID)
		if err != nil {
			t.Fatal(err)
		}
		if book.Format != expectedFormat || !book.HasCover {
			t.Fatalf("got format %q and cover %v", book.Format, book.HasCover)
		}
		if _, err := os.Stat(books.FilePath(book)); err != nil {
			t.Fatal(err)
		}
	}

	for _, format := range []string{"mobi", "azw3", "fb2"} {
		t.Run(format, func(t *testing.T) {
			if books.tools.ebookConvert == "" {
				t.Skip("ebook-convert not installed")
			}
			source := filepath.Join(t.TempDir(), "in.epub")
			if err := os.WriteFile(source, epubtest.Build(t, "Convert "+format, "A Writer"), 0o600); err != nil {
				t.Fatal(err)
			}
			converted := filepath.Join(t.TempDir(), "book."+format)
			if err := runProgram(context.Background(), 5*time.Minute, books.tools.ebookConvert, source, converted); err != nil {
				t.Fatal(err)
			}
			assertAdded(t, converted, formatEPUB)
		})
	}

	t.Run("pdf", func(t *testing.T) {
		if books.tools.pdftoppm == "" {
			t.Skip("pdftoppm not installed")
		}
		path := filepath.Join(t.TempDir(), "Author - Paper.pdf")
		const onePagePDF = "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n" +
			"2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n" +
			"3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 300]>>endobj\n" +
			"trailer<</Root 1 0 R>>\n%%EOF\n"
		if err := os.WriteFile(path, []byte(onePagePDF), 0o600); err != nil {
			t.Fatal(err)
		}
		assertAdded(t, path, formatPDF)
	})
}
