// Package httpx provides small HTTP/JSON boundary helpers for APIs.
// It intentionally uses encoding/json/v2 (Go 1.27+).
package httpx

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
)

const DefaultMaxBodyBytes int64 = 1 << 20 // 1 MiB

// RequestError describes a rejected request. Its Message is safe to show to
// clients; its Cause can be logged separately, but should not be exposed.
type RequestError struct {
	Status  int
	Message string
	Cause   error
}

func (e *RequestError) Error() string { return e.Message }
func (e *RequestError) Unwrap() error { return e.Cause }

type validator interface{ Validate() error }

// ReadJSON decodes exactly one JSON value with a request size limit.
// Unknown fields are rejected, as are duplicate JSON object keys by json/v2.
// A top-level null is rejected rather than decoded as a zero value.
// A zero or negative maxBytes uses DefaultMaxBodyBytes.
//
// If T or *T has a Validate() error method, it runs after decoding. A failure
// becomes a 422 with a generic message and the original error as Cause. To
// choose what the client sees, return a *RequestError from Validate.
func ReadJSON[T any](w http.ResponseWriter, r *http.Request, maxBytes int64) (T, error) {
	var result T
	contentType := r.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || (mediaType != "application/json" && !strings.HasSuffix(mediaType, "+json")) {
		return result, &RequestError{Status: http.StatusUnsupportedMediaType, Message: "Content-Type must be application/json"}
	}
	if r.Body == nil {
		return result, &RequestError{Status: http.StatusBadRequest, Message: "request body is empty"}
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBodyBytes
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	defer r.Body.Close()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return result, &RequestError{Status: http.StatusRequestEntityTooLarge, Message: "request body too large", Cause: err}
		}
		return result, &RequestError{Status: http.StatusBadRequest, Message: "could not read request body", Cause: err}
	}
	if bytes.Equal(bytes.TrimSpace(body), []byte("null")) {
		return result, &RequestError{Status: http.StatusBadRequest, Message: "request body must not be null"}
	}
	if err := json.Unmarshal(body, &result, json.RejectUnknownMembers(true)); err != nil {
		return result, &RequestError{Status: http.StatusBadRequest, Message: "invalid JSON request body", Cause: err}
	}
	if err := validate(&result); err != nil {
		var requestError *RequestError
		if errors.As(err, &requestError) {
			return result, requestError
		}
		return result, &RequestError{Status: http.StatusUnprocessableEntity, Message: "request validation failed", Cause: err}
	}
	return result, nil
}

func validate[T any](value *T) error {
	if v, ok := any(value).(validator); ok {
		return v.Validate()
	}
	// Covers T being a pointer type itself, as in ReadJSON[*Message].
	if v, ok := any(*value).(validator); ok {
		return v.Validate()
	}
	return nil
}

// WriteJSON serializes the whole response before committing the status and
// headers. A write failure after headers commit cannot be recovered.
func WriteJSON(w http.ResponseWriter, status int, value any) error {
	return writeJSON(w, status, "application/json; charset=utf-8", value)
}

func writeJSON(w http.ResponseWriter, status int, mediaType string, value any) error {
	if status < 200 || status > 599 || status == http.StatusNoContent || status == http.StatusResetContent || status == http.StatusNotModified {
		return fmt.Errorf("httpx: status %d cannot carry JSON", status)
	}
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("httpx: marshal JSON: %w", err)
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, err = w.Write(append(data, '\n'))
	return err
}
