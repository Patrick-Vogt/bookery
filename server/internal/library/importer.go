package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
)

// Outcomes of importing one file.
const (
	ImportAdded     = "added"
	ImportDuplicate = "duplicate"
	ImportFailed    = "failed"
)

// ImportResult is what happened to one file.
type ImportResult struct {
	File   string `json:"file"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// ImportStatus describes the current or last folder import.
type ImportStatus struct {
	Folder    string         `json:"folder"`
	IsRunning bool           `json:"running"`
	Total     int            `json:"total"`
	Done      int            `json:"done"`
	Results   []ImportResult `json:"results"`
}

// Importer adds every book in one server folder, in the background.
type Importer struct {
	library *Library
	folder  string

	mu         sync.Mutex // guards status
	status     ImportStatus
	background sync.WaitGroup
}

// NewImporter returns an Importer for folder. An empty folder disables it.
func NewImporter(library *Library, folder string) *Importer {
	return &Importer{library: library, folder: folder, status: ImportStatus{Folder: folder}}
}

// IsEnabled reports whether an import folder is configured.
func (i *Importer) IsEnabled() bool { return i.folder != "" }

// Wait blocks until a running import has stopped.
func (i *Importer) Wait() { i.background.Wait() }

// Status returns a copy that is safe to read while an import runs.
func (i *Importer) Status() ImportStatus {
	i.mu.Lock()
	defer i.mu.Unlock()

	status := i.status
	status.Results = append([]ImportResult{}, i.status.Results...)
	return status
}

// Start scans the folder and adds its books until done or ctx is cancelled.
// Source files stay where they are; a second run reports duplicates.
func (i *Importer) Start(ctx context.Context) error {
	if !i.IsEnabled() {
		return apperror.Invalid("Set BOOKERY_IMPORT_DIR on the server to use folder import.")
	}
	i.mu.Lock()
	defer i.mu.Unlock()

	if i.status.IsRunning {
		return apperror.New(apperror.KindConflict, "an import is already running")
	}
	files, err := i.findBooks()
	if err != nil {
		return apperror.New(apperror.KindConflict, fmt.Sprintf("read import folder: %v", err))
	}
	i.status = ImportStatus{Folder: i.folder, IsRunning: true, Total: len(files)}
	i.background.Go(func() { i.addAll(ctx, files) })
	return nil
}

// findBooks lists supported files, skipping hidden files, folders and links.
func (i *Importer) findBooks() ([]string, error) {
	var files []string
	err := filepath.WalkDir(i.folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		isHidden := strings.HasPrefix(entry.Name(), ".") && path != i.folder
		switch {
		case isHidden && entry.IsDir():
			return filepath.SkipDir
		case !isHidden && entry.Type().IsRegular() && isSupported(formatOf(path)):
			files = append(files, path)
		}
		return nil
	})
	return files, err
}

func (i *Importer) addAll(ctx context.Context, files []string) {
	for _, path := range files {
		if ctx.Err() != nil {
			break
		}
		i.record(i.addOne(ctx, path))
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.status.IsRunning = false
}

func (i *Importer) addOne(ctx context.Context, path string) ImportResult {
	name, err := filepath.Rel(i.folder, path)
	if err != nil {
		name = filepath.Base(path)
	}
	_, err = i.library.Add(ctx, path, filepath.Base(path))
	switch {
	case errors.Is(err, ErrDuplicate):
		return ImportResult{File: name, Status: ImportDuplicate}
	case err != nil:
		return ImportResult{File: name, Status: ImportFailed, Error: err.Error()}
	}
	return ImportResult{File: name, Status: ImportAdded}
}

func (i *Importer) record(result ImportResult) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.status.Done++
	i.status.Results = append(i.status.Results, result)
}
