package httpx

import (
	"mime"
	"net/http"
	"net/url"
)

// ReadForm reads and closes an application/x-www-form-urlencoded request body.
// It excludes URL query parameters and leaves r.Form and r.PostForm untouched.
// A zero or negative maxBytes uses DefaultMaxBodyBytes.
func ReadForm(w http.ResponseWriter, r *http.Request, maxBytes int64) (url.Values, error) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		return nil, &RequestError{Status: http.StatusUnsupportedMediaType, Message: "Content-Type must be application/x-www-form-urlencoded"}
	}
	body, err := readBody(w, r, maxBytes)
	if err != nil {
		return nil, err
	}
	form, err := url.ParseQuery(string(body))
	if err != nil {
		return nil, &RequestError{Status: http.StatusBadRequest, Message: "invalid form request body", Cause: err}
	}
	return form, nil
}
