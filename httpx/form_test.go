package httpx

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestReadForm(t *testing.T) {
	const body = "name=Ada+Lovelace&tag=c%2B%2B&tag=go"
	r := httptest.NewRequest(http.MethodPost, "/?tag=query&admin=true", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
	form, err := ReadForm(httptest.NewRecorder(), r, int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	if form.Get("name") != "Ada Lovelace" || !slices.Equal(form["tag"], []string{"c++", "go"}) || form.Has("admin") {
		t.Fatalf("got %#v", form)
	}
}

func TestReadFormErrors(t *testing.T) {
	const mediaType = "application/x-www-form-urlencoded"
	for _, tc := range []struct {
		name, contentType, body string
		limit                   int64
		status                  int
	}{
		{"missing content type", "", "a=b", 0, 415},
		{"multipart", "multipart/form-data; boundary=x", "", 0, 415},
		{"malformed escape", mediaType, "valid=yes&bad=%xx", 0, 400},
		{"too large", mediaType, "a=b", 2, 413},
		{"default limit", mediaType, strings.Repeat("x", int(DefaultMaxBodyBytes)+1), 0, 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			r.Header.Set("Content-Type", tc.contentType)
			form, err := ReadForm(httptest.NewRecorder(), r, tc.limit)
			if input, ok := errors.AsType[*RequestError](err); !ok || input.Status != tc.status || form != nil {
				t.Fatalf("got %#v, %#v", form, err)
			}
		})
	}
}
