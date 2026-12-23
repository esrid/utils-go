package httpx

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

const (
	maxHeaderBytes  = 64 << 10
	shutdownTimeout = 10 * time.Second
)

// Serve listens on addr with timeouts that stop slow clients from holding
// connections open. When ctx is cancelled it stops accepting connections and
// gives requests in progress 10 seconds to finish before closing them.
// It returns nil after a clean shutdown.
//
// Reading a request may take 15 seconds and writing a response 30. For
// streaming or large transfers, extend the deadlines in that handler with
// http.ResponseController. Serve speaks plain HTTP: terminate TLS in front.
func Serve(ctx context.Context, addr string, handler http.Handler) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return serve(ctx, ln, handler, shutdownTimeout)
}

func serve(ctx context.Context, ln net.Listener, handler http.Handler, grace time.Duration) error {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second, // includes the body
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    maxHeaderBytes,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	// ctx is already cancelled, so the grace period needs its own context.
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), grace)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		return errors.Join(err, srv.Close())
	}
	return nil
}
