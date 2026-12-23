package httpx

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type userPayload struct {
	Name string `json:"name"`
}

func newJSONRequest(body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return r
}

func TestReadJSON(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		got, err := ReadJSON[userPayload](httptest.NewRecorder(), newJSONRequest(`{"name":"Alice"}`), 1024)
		if err != nil || got.Name != "Alice" {
			t.Fatalf("got %#v, %v", got, err)
		}
	})
	t.Run("unknown field rejected", func(t *testing.T) {
		_, err := ReadJSON[userPayload](httptest.NewRecorder(), newJSONRequest(`{"name":"Alice","extra":1}`), 1024)
		if input, ok := errors.AsType[*RequestError](err); !ok || input.Status != 400 {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("duplicate key rejected", func(t *testing.T) {
		_, err := ReadJSON[userPayload](httptest.NewRecorder(), newJSONRequest(`{"name":"A","name":"B"}`), 1024)
		if input, ok := errors.AsType[*RequestError](err); !ok || input.Status != 400 {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("multiple JSON values rejected", func(t *testing.T) {
		_, err := ReadJSON[userPayload](httptest.NewRecorder(), newJSONRequest(`{"name":"A"} {"name":"B"}`), 1024)
		if err == nil {
			t.Fatal("expected rejection")
		}
	})
	t.Run("oversize rejected", func(t *testing.T) {
		_, err := ReadJSON[userPayload](httptest.NewRecorder(), newJSONRequest(`{"name":"something long"}`), 12)
		if input, ok := errors.AsType[*RequestError](err); !ok || input.Status != 413 {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("bad media type rejected", func(t *testing.T) {
		r := newJSONRequest(`{}`)
		r.Header.Set("Content-Type", "text/plain")
		_, err := ReadJSON[userPayload](httptest.NewRecorder(), r, 1024)
		if input, ok := errors.AsType[*RequestError](err); !ok || input.Status != 415 {
			t.Fatalf("got %v", err)
		}
	})
}

func TestWriteJSON(t *testing.T) {
	w := httptest.NewRecorder()
	err := WriteJSON(w, 200, userPayload{Name: "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/json; charset=utf-8" || !strings.Contains(w.Body.String(), `"name":"Alice"`) {
		t.Fatalf("status=%d, headers=%v, body=%s", w.Code, w.Header(), w.Body.String())
	}
}

func TestWriteJSONNoPartialResponseOnMarshalError(t *testing.T) {
	w := httptest.NewRecorder()
	if err := WriteJSON(w, 200, make(chan int)); err == nil {
		t.Fatal("expected marshal error")
	}
	if w.Code != 200 || w.Body.Len() != 0 || w.Header().Get("Content-Type") != "" {
		t.Fatalf("unexpected committed response: %+v", w)
	}
}

func TestWriteProblem(t *testing.T) {
	w := httptest.NewRecorder()
	err := WriteProblem(w, Problem{Status: 404, Detail: "not found"})
	if err != nil {
		t.Fatal(err)
	}
	if w.Code != 404 || w.Header().Get("Content-Type") != "application/problem+json" || !strings.Contains(w.Body.String(), `"title":"Not Found"`) {
		t.Fatalf("status=%d, headers=%v, body=%s", w.Code, w.Header(), w.Body.String())
	}
}

func TestReadJSONRejectsNull(t *testing.T) {
	for _, body := range []string{"null", " null\n"} {
		_, err := ReadJSON[userPayload](httptest.NewRecorder(), newJSONRequest(body), 1024)
		if input, ok := errors.AsType[*RequestError](err); !ok || input.Status != 400 {
			t.Fatalf("%q: got %v", body, err)
		}
	}
}

var errNameRequired = errors.New("internal detail")

type validatedPayload struct {
	Name string `json:"name"`
}

func (p *validatedPayload) Validate() error {
	switch p.Name {
	case "":
		return errNameRequired
	case "taken":
		return &RequestError{Status: http.StatusConflict, Message: "name already taken"}
	}
	return nil
}

func TestReadJSONValidate(t *testing.T) {
	read := func(body string) error {
		_, err := ReadJSON[validatedPayload](httptest.NewRecorder(), newJSONRequest(body), 1024)
		_, pointerErr := ReadJSON[*validatedPayload](httptest.NewRecorder(), newJSONRequest(body), 1024)
		if (err == nil) != (pointerErr == nil) {
			t.Fatalf("value and pointer types differ: %v / %v", err, pointerErr)
		}
		return err
	}
	if err := read(`{"name":"Alice"}`); err != nil {
		t.Fatal(err)
	}
	err := read(`{}`)
	input, ok := errors.AsType[*RequestError](err)
	if !ok || input.Status != 422 || !errors.Is(err, errNameRequired) {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(input.Message, "internal detail") {
		t.Fatal("validation cause exposed in Message")
	}
	err = read(`{"name":"taken"}`)
	if input, ok := errors.AsType[*RequestError](err); !ok || input.Status != 409 {
		t.Fatalf("got %v", err)
	}
}
