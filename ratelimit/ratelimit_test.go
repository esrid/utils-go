package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func TestMiddlewareAndPeerKey(t *testing.T) {
	l, err := New(Config{Rate: rate.Every(time.Hour), Burst: 1, MaxEntries: 2, IdleTTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	hits := 0
	handler := l.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++; w.WriteHeader(204) }))
	for n := 0; n < 2; n++ {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = "192.0.2.1:1234"
		r.Header.Set("X-Forwarded-For", "198.51.100.55")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if n == 0 && w.Code != 204 {
			t.Fatal(w.Code)
		}
		if n == 1 && (w.Code != 429 || w.Header().Get("Retry-After") == "") {
			t.Fatal(w.Code)
		}
	}
	if hits != 1 {
		t.Fatal(hits)
	}
	if ClientIP(httptest.NewRequest("GET", "/", nil)) == "" {
		t.Fatal("empty key")
	}
}

func TestCapacityFailClosedAndPrune(t *testing.T) {
	l, _ := New(Config{Rate: rate.Every(time.Second), Burst: 1, MaxEntries: 1, IdleTTL: time.Hour})
	if !l.Allow("one") {
		t.Fatal("first key rejected")
	}
	if l.Allow("two") {
		t.Fatal("capacity should reject unknown key")
	}
	l.mu.Lock()
	l.buckets["one"].lastSeen = time.Now().Add(-2 * time.Hour)
	l.mu.Unlock()
	if l.Prune() != 1 {
		t.Fatal("expected prune")
	}
	if !l.Allow("two") {
		t.Fatal("new key should fit")
	}
}

func TestInvalidConfig(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("accepted invalid config")
	}
}
