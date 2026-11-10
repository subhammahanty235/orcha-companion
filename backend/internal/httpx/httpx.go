// Package httpx holds JSON helpers, errors and middleware shared by handlers.
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
)

// MaxBodyBytes is the default request body limit.
const MaxBodyBytes = 64 << 10

// Error is an API error with a stable machine-readable code.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Errorf builds an *Error.
func Errorf(status int, code, format string, args ...any) *Error {
	return &Error{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

// Common errors.
var (
	ErrUnauthorized = &Error{http.StatusUnauthorized, "unauthorized", "Please sign in."}
	ErrNotFound     = &Error{http.StatusNotFound, "not_found", "Not found."}
)

// JSON writes v as JSON with the given status.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// WriteError writes err as a JSON error. Unknown errors become a generic 500
// and are logged, so internal details never reach the client.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	if !errors.As(err, &e) {
		slog.ErrorContext(r.Context(), "internal error", "err", err, "path", r.URL.Path)
		e = &Error{http.StatusInternalServerError, "internal", "Something went wrong. Please try again."}
	}
	JSON(w, e.Status, map[string]any{"error": map[string]string{"code": e.Code, "message": e.Message}})
}

// Decode reads a JSON body into v, rejecting unknown fields and bodies over
// the limit set by the BodyLimit middleware.
func Decode(r *http.Request, v any) error {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		return Errorf(http.StatusUnsupportedMediaType, "invalid_content_type", "Content-Type must be application/json.")
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return Errorf(http.StatusRequestEntityTooLarge, "request_too_large", "Request body is too large.")
		}
		return Errorf(http.StatusBadRequest, "invalid_json", "Invalid request body: %s", cleanJSONError(err))
	}
	if dec.More() {
		return Errorf(http.StatusBadRequest, "invalid_json", "Request body must contain one JSON object.")
	}
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		return Errorf(http.StatusRequestEntityTooLarge, "request_too_large", "Request body is too large.")
	}
	return nil
}

func cleanJSONError(err error) string {
	msg := err.Error()
	msg = strings.TrimPrefix(msg, "json: ")
	if len(msg) > 120 {
		msg = msg[:120]
	}
	return msg
}

// Validation collects field errors into one 422 response.
type Validation map[string]string

// Add records a field error.
func (v Validation) Add(field, msg string) { v[field] = msg }

// Err returns nil when there are no field errors.
func (v Validation) Err() error {
	if len(v) == 0 {
		return nil
	}
	parts := make([]string, 0, len(v))
	for k, m := range v {
		parts = append(parts, k+": "+m)
	}
	return &ValidationError{Fields: v, msg: strings.Join(parts, "; ")}
}

// ValidationError is returned for invalid input.
type ValidationError struct {
	Fields map[string]string
	msg    string
}

func (e *ValidationError) Error() string { return e.msg }

// WriteErr handles both *Error and *ValidationError.
func WriteErr(w http.ResponseWriter, r *http.Request, err error) {
	var ve *ValidationError
	if errors.As(err, &ve) {
		JSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{
			"code": "validation_failed", "message": "Please check the highlighted fields.", "fields": ve.Fields}})
		return
	}
	WriteError(w, r, err)
}
