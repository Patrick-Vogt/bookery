package library

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	conversionTimeout = 5 * time.Minute
	renderTimeout     = time.Minute
	killDelay         = 10 * time.Second
	loggedOutputLines = 15
)

// Kindle doesn't take these by email, so Calibre turns them into EPUB.
var convertibleFormats = []string{"mobi", "azw", "azw3", "fb2"}

func isConvertible(format string) bool {
	for _, candidate := range convertibleFormats {
		if candidate == format {
			return true
		}
	}
	return false
}

// externalTools are optional programs. An empty path means "not installed".
type externalTools struct {
	ebookConvert string // Calibre, for the convertible formats
	pdftoppm     string // Poppler, for PDF covers
}

func findExternalTools() externalTools {
	lookUp := func(names ...string) string {
		for _, name := range names {
			if path, err := exec.LookPath(name); err == nil {
				return path
			}
		}
		return ""
	}
	return externalTools{
		ebookConvert: lookUp("ebook-convert", "/Applications/calibre.app/Contents/MacOS/ebook-convert"),
		pdftoppm:     lookUp("pdftoppm"),
	}
}

// AcceptedExtensions lists the file types that can be added on this server.
func (l *Library) AcceptedExtensions() []string {
	extensions := []string{"." + formatEPUB, "." + formatPDF}
	if l.tools.ebookConvert != "" {
		for _, format := range convertibleFormats {
			extensions = append(extensions, "."+format)
		}
	}
	return extensions
}

func runProgram(ctx context.Context, timeout time.Duration, program string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	command := exec.CommandContext(ctx, program, args...)
	command.Env = append(os.Environ(), "QT_QPA_PLATFORM=offscreen") // Calibre has no screen
	command.WaitDelay = killDelay
	output, err := command.CombinedOutput()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(string(output)), "\n")
		slog.Warn("external program failed",
			"program", program, "error", err, "output", lines[max(0, len(lines)-loggedOutputLines):])
		return fmt.Errorf("run %s: %w", filepath.Base(program), err)
	}
	return nil
}

// convertToEPUB returns the converted file. It keeps the original's hash, so
// adding the same source again is still recognised.
func (l *Library) convertToEPUB(ctx context.Context, file incomingFile) (incomingFile, error) {
	l.conversionLock.Lock()
	defer l.conversionLock.Unlock()

	converted := filepath.Join(file.workDir, "converted."+formatEPUB)
	if err := runProgram(ctx, conversionTimeout, l.tools.ebookConvert, file.path, converted); err != nil {
		return incomingFile{}, errors.New("conversion failed; the file may be damaged or DRM protected")
	}
	info, err := os.Stat(converted)
	if err != nil {
		return incomingFile{}, err
	}
	file.path, file.format, file.sizeBytes = converted, formatEPUB, info.Size()
	return file, nil
}

// renderPDFCover renders the first page. It returns nil if that isn't possible,
// because a PDF without a cover is still a book.
func (l *Library) renderPDFCover(ctx context.Context, file incomingFile) []byte {
	if l.tools.pdftoppm == "" {
		return nil
	}
	outputStem := filepath.Join(file.workDir, "page")
	err := runProgram(ctx, renderTimeout, l.tools.pdftoppm,
		"-f", "1", "-l", "1", "-singlefile", "-jpeg", "-scale-to", "900", file.path, outputStem)
	if err != nil {
		return nil // already logged
	}
	cover, err := os.ReadFile(outputStem + ".jpg")
	if err != nil {
		return nil
	}
	return cover
}
