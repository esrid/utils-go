package httpx

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

// startServe runs serve on a free port with one request already in progress.
// The handler finishes when release is closed.
func startServe(t *testing.T, grace time.Duration) (stop context.CancelFunc, release chan struct{}, served, got chan error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	started := make(chan struct{})
	release = make(chan struct{})
	served, got = make(chan error, 1), make(chan error, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		io.WriteString(w, "done")
	})
	go func() { served <- serve(ctx, ln, handler, grace) }()
	go func() {
		client := &http.Client{Transport: &http.Transport{}, Timeout: 10 * time.Second}
		resp, err := client.Get("http://" + ln.Addr().String())
		if err == nil {
			var body []byte
			body, err = io.ReadAll(resp.Body)
			resp.Body.Close()
			if err == nil && string(body) != "done" {
				err = errors.New("unexpected body: " + string(body))
			}
		}
		got <- err
	}()
	select {
	case <-started:
	case err := <-got:
		t.Fatalf("request failed early: %v", err)
	}
	return stop, release, served, got
}

func TestServeFinishesRequestsInProgress(t *testing.T) {
	stop, release, served, got := startServe(t, 5*time.Second)
	stop()
	select {
	case err := <-served:
		t.Fatalf("returned before the request finished: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-got; err != nil {
		t.Errorf("request: %v", err)
	}
	if err := <-served; err != nil {
		t.Errorf("serve: %v", err)
	}
}

func TestServeClosesRequestsAfterGrace(t *testing.T) {
	stop, release, served, got := startServe(t, 20*time.Millisecond)
	defer close(release)
	stop()
	if err := <-served; !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("serve = %v, want deadline exceeded", err)
	}
	if err := <-got; err == nil {
		t.Error("request succeeded, want a closed connection")
	}
}

func TestServeAddressInUse(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if err := Serve(t.Context(), ln.Addr().String(), http.NotFoundHandler()); err == nil {
		t.Fatal("want an error for an address in use")
	}
}
