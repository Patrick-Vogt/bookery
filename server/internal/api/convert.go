package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Formats that Kindle won't take by mail; Calibre turns them into EPUB.
var convertible = map[string]bool{"mobi": true, "azw": true, "azw3": true, "fb2": true}

// tools are optional external programs. An empty path means "not installed".
type tools struct {
	ebookConvert string // Calibre, for the convertible formats
	pdftoppm     string // Poppler, for PDF covers
}

func findTools() tools {
	look := func(names ...string) string {
		for _, n := range names {
			if p, err := exec.LookPath(n); err == nil {
				return p
			}
		}
		return ""
	}
	return tools{
		ebookConvert: look("ebook-convert", "/Applications/calibre.app/Contents/MacOS/ebook-convert"),
		pdftoppm:     look("pdftoppm"),
	}
}

func run(ctx context.Context, timeout time.Duration, program string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = append(os.Environ(), "QT_QPA_PLATFORM=offscreen")
	cmd.WaitDelay = 10 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		slog.Warn("external program failed", "program", program, "error", err, "output", lines[max(0, len(lines)-15):])
		return fmt.Errorf("%w", err)
	}
	return nil
}

// convert writes src as an EPUB to dst. Both arguments are paths we chose.
func (s *Server) convert(ctx context.Context, src, dst string) error {
	// Calibre needs a lot of memory, so one book at a time.
	s.converting.Lock()
	defer s.converting.Unlock()
	if err := run(ctx, 5*time.Minute, s.tools.ebookConvert, src, dst); err != nil {
		return errors.New("conversion failed; the file may be damaged or DRM protected")
	}
	return nil
}

// pdfCover renders the first page. A PDF without a cover is still a book.
func (s *Server) pdfCover(ctx context.Context, src, workDir string) []byte {
	if s.tools.pdftoppm == "" {
		return nil
	}
	out := workDir + "/page"
	if err := run(ctx, time.Minute, s.tools.pdftoppm, "-f", "1", "-l", "1", "-singlefile", "-jpeg", "-scale-to", "900", src, out); err != nil {
		return nil
	}
	b, err := os.ReadFile(out + ".jpg")
	if err != nil {
		return nil
	}
	return b
}
