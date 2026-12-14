package httpapi

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"

	"github.com/Patrick-Vogt/bookery/server/internal/account"
	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
	"github.com/Patrick-Vogt/bookery/server/internal/library"
)

const (
	maxUploadBytes = library.MaxFileBytes + 1<<20 // room for the multipart wrapping
	maxImageBytes  = 20 << 20
)

// requestedBook returns the book named in the path.
func (s *Server) requestedBook(r *http.Request, user account.User) (library.Book, error) {
	bookID, err := pathID(r)
	if err != nil {
		return library.Book{}, err
	}
	return s.Library.Find(r.Context(), user.ID, bookID)
}

// writeBook answers with the current state of a book.
func (s *Server) writeBook(w http.ResponseWriter, r *http.Request, user account.User, code int, bookID int64) error {
	book, err := s.Library.Find(r.Context(), user.ID, bookID)
	if err != nil {
		return err
	}
	return writeJSON(w, code, book)
}

func (s *Server) listBooks(w http.ResponseWriter, r *http.Request, user account.User) error {
	parameters := r.URL.Query()
	query := library.Query{
		Search:   parameters.Get("q"),
		Sort:     parameters.Get("sort"),
		Author:   parameters.Get("author"),
		Language: parameters.Get("language"),
	}
	if isRead, err := strconv.ParseBool(parameters.Get("read")); err == nil {
		query.IsRead = &isRead
	}
	books, err := s.Library.List(r.Context(), user.ID, query)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, books)
}

func (s *Server) getBook(w http.ResponseWriter, r *http.Request, user account.User) error {
	book, err := s.requestedBook(r, user)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, book)
}

// uploadBook takes one file per request, so the client can show progress.
func (s *Server) uploadBook(w http.ResponseWriter, r *http.Request, user account.User) error {
	upload, err := s.receiveUpload(w, r)
	if err != nil {
		return err
	}
	defer os.Remove(upload.path)

	bookID, err := s.Library.Add(r.Context(), upload.path, upload.fileName)
	switch {
	case errors.Is(err, library.ErrDuplicate):
		return apperror.New(apperror.KindConflict, "This book is already in the library.")
	case errors.Is(err, library.ErrUnsupportedFormat):
		return apperror.Invalid("Only EPUB, PDF, MOBI, AZW, AZW3 and FB2 files can be added.")
	case err != nil:
		return apperror.New(apperror.KindUnprocessable, "Couldn't read this file: "+err.Error())
	}

	// The dashboard asks for this only for small batches, never for bulk adds.
	if r.URL.Query().Get("synopsis") == "auto" {
		book, err := s.Library.Find(r.Context(), user.ID, bookID)
		if err != nil {
			return err
		}
		s.Synopses.WriteIfMissing(r.Context(), book)
	}
	return s.writeBook(w, r, user, http.StatusCreated, bookID)
}

type uploadedFile struct {
	path     string // temporary file that the caller removes
	fileName string // name on the person's device
}

// receiveUpload streams the "file" field of a multipart request to disk.
func (s *Server) receiveUpload(w http.ResponseWriter, r *http.Request) (uploadedFile, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	reader, err := r.MultipartReader()
	if err != nil {
		return uploadedFile{}, apperror.Invalid("Upload a file as multipart/form-data.")
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "file" || part.FileName() == "" {
		return uploadedFile{}, apperror.Invalid(`Send the book in a field called "file".`)
	}

	temporary, err := s.Library.TempFile("upload-*")
	if err != nil {
		return uploadedFile{}, err
	}
	_, copyErr := io.Copy(temporary, part)
	closeErr := temporary.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		_ = os.Remove(temporary.Name())
		return uploadedFile{}, apperror.Invalid("The upload failed or the file is too large.")
	}
	return uploadedFile{path: temporary.Name(), fileName: part.FileName()}, nil
}

func (s *Server) updateBook(w http.ResponseWriter, r *http.Request, user account.User) error {
	book, err := s.requestedBook(r, user)
	if err != nil {
		return err
	}
	// Decoding over the current values keeps the fields that weren't sent.
	changes := book.Changes()
	if err := readJSON(w, r, &changes); err != nil {
		return err
	}
	if err := s.Library.Update(r.Context(), book.ID, changes); err != nil {
		return err
	}
	return s.writeBook(w, r, user, http.StatusOK, book.ID)
}

func (s *Server) deleteBook(w http.ResponseWriter, r *http.Request, admin account.User) error {
	book, err := s.requestedBook(r, admin)
	if err != nil {
		return err
	}
	if err := s.Library.Delete(r.Context(), book.ID); err != nil {
		return err
	}
	return writeNoContent(w)
}

func (s *Server) getCover(w http.ResponseWriter, r *http.Request, user account.User) error {
	book, err := s.requestedBook(r, user)
	if err != nil {
		return err
	}
	if !book.HasCover {
		return apperror.New(apperror.KindNotFound, "This book has no cover.")
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeFile(w, r, s.Library.CoverPath(book.ID))
	return nil
}

// replaceCover takes the image itself as the request body.
func (s *Server) replaceCover(w http.ResponseWriter, r *http.Request, user account.User) error {
	book, err := s.requestedBook(r, user)
	if err != nil {
		return err
	}
	imageData, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxImageBytes))
	if err != nil {
		return apperror.Invalid("The image is larger than 20 MB.")
	}
	if err := s.Library.ReplaceCover(r.Context(), book.ID, imageData); err != nil {
		return err
	}
	return s.writeBook(w, r, user, http.StatusOK, book.ID)
}

func (s *Server) setRead(w http.ResponseWriter, r *http.Request, user account.User) error {
	book, err := s.requestedBook(r, user)
	if err != nil {
		return err
	}
	var request struct {
		IsRead bool `json:"read"`
	}
	if err := readJSON(w, r, &request); err != nil {
		return err
	}
	if err := s.Library.SetRead(r.Context(), user.ID, book.ID, request.IsRead); err != nil {
		return err
	}
	return s.writeBook(w, r, user, http.StatusOK, book.ID)
}

func (s *Server) getImport(w http.ResponseWriter, _ *http.Request, _ account.User) error {
	return writeJSON(w, http.StatusOK, s.Importer.Status())
}

func (s *Server) startImport(w http.ResponseWriter, _ *http.Request, _ account.User) error {
	// The import outlives this request, so it gets the server's context.
	if err := s.Importer.Start(s.lifetime); err != nil {
		return err
	}
	return writeJSON(w, http.StatusAccepted, s.Importer.Status())
}
