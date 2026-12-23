package httpx

import (
	"errors"
	"io"
	"net/http"
)

func readBody(w http.ResponseWriter, r *http.Request, maxBytes int64) ([]byte, error) {
	if r.Body == nil {
		return nil, &RequestError{Status: http.StatusBadRequest, Message: "request body is empty"}
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBodyBytes
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	defer r.Body.Close()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return nil, &RequestError{Status: http.StatusRequestEntityTooLarge, Message: "request body too large", Cause: err}
		}
		return nil, &RequestError{Status: http.StatusBadRequest, Message: "could not read request body", Cause: err}
	}
	return body, nil
}
