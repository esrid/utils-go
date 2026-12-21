package session

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	store, err := NewMemoryStore(2)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := New(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	if err := mgr.Issue(ctx, w, "user-123"); err != nil {
		t.Fatal(err)
	}
	var token *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == CookieName {
			token = c
		}
	}
	if token == nil || !token.Secure || !token.HttpOnly || token.Path != "/" || token.SameSite != http.SameSiteLaxMode {
		t.Fatalf("unsafe cookie %#v", token)
	}
	r := httptest.NewRequest("GET", "https://example.test/", nil)
	r.AddCookie(token)
	record, err := mgr.Read(ctx, r)
	if err != nil || record.UserID != "user-123" {
		t.Fatalf("record=%+v err=%v", record, err)
	}
	if err := mgr.Revoke(ctx, httptest.NewRecorder(), r); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Read(ctx, r); !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}
}

func TestSessionRotationAndCapacity(t *testing.T) {
	ctx := context.Background()
	store, _ := NewMemoryStore(1)
	mgr, _ := New(store, time.Hour)
	a := httptest.NewRecorder()
	if err := mgr.Issue(ctx, a, "a"); err != nil {
		t.Fatal(err)
	}
	b := httptest.NewRecorder()
	if err := mgr.Issue(ctx, b, "b"); !errors.Is(err, ErrStoreFull) {
		t.Fatalf("want ErrStoreFull: %v", err)
	}
	r := httptest.NewRequest("GET", "https://example.test/", nil)
	r.AddCookie(a.Result().Cookies()[0])
	c := httptest.NewRecorder()
	if err := mgr.Replace(ctx, c, r, "b"); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Read(ctx, r); !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}
	newReq := httptest.NewRequest("GET", "https://example.test/", nil)
	newReq.AddCookie(c.Result().Cookies()[len(c.Result().Cookies())-1])
	if rec, err := mgr.Read(ctx, newReq); err != nil || rec.UserID != "b" {
		t.Fatalf("rec=%v err=%v", rec, err)
	}
}

func TestExpiredAndMalformed(t *testing.T) {
	store, _ := NewMemoryStore(1)
	mgr, _ := New(store, time.Hour)
	r := httptest.NewRequest("GET", "https://example.test/", nil)
	r.AddCookie(&http.Cookie{Name: CookieName, Value: "not-a-session"})
	if _, err := mgr.Read(context.Background(), r); !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}
	key := [32]byte{42}
	if err := store.Put(context.Background(), key, Record{UserID: "alice", ExpiresAt: time.Now().Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	store.records[key] = Record{UserID: "alice", ExpiresAt: time.Now().Add(-time.Second)}
	store.mu.Unlock()
	if _, ok, err := store.Get(context.Background(), key); err != nil || ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}
