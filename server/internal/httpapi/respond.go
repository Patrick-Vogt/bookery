package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
)

const maxJSONBytes = 1 << 20

var statusCodes = map[apperror.Kind]int{
	apperror.KindInvalid:         http.StatusBadRequest,
	apperror.KindUnauthorized:    http.StatusUnauthorized,
	apperror.KindForbidden:       http.StatusForbidden,
	apperror.KindNotFound:        http.StatusNotFound,
	apperror.KindConflict:        http.StatusConflict,
	apperror.KindTooLarge:        http.StatusRequestEntityTooLarge,
	apperror.KindUnprocessable:   http.StatusUnprocessableEntity,
	apperror.KindTooManyRequests: http.StatusTooManyRequests,
	apperror.KindUpstream:        http.StatusBadGateway,
}

// writeError shows app errors to the person and hides everything else.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	code := http.StatusInternalServerError
	message := "Something went wrong. Check the server log."

	var appError *apperror.Error
	if errors.As(err, &appError) {
		code, message = statusCodes[appError.Kind], appError.Message
	} else {
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	}
	if err := writeJSON(w, code, map[string]string{"error": message}); err != nil {
		slog.Warn("could not send the error", "error", err)
	}
}

func writeJSON(w http.ResponseWriter, code int, body any) error {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	return json.NewEncoder(w).Encode(body)
}

func writeNoContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// readJSON decodes the request body into target.
func readJSON(w http.ResponseWriter, r *http.Request, target any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBytes))
	if err := decoder.Decode(target); err != nil {
		return apperror.Invalid("The request is not valid JSON.")
	}
	return nil
}

// pathID reads the {id} part of the route.
func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, apperror.NotFound()
	}
	return id, nil
}
