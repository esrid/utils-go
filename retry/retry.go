// Package retry retries transient operations with context-aware waits.
// Only retry operations when repeating them is safe (for example, idempotent
// reads, or writes protected by an idempotency key).
package retry

import (
	"context"
	"errors"
	"time"
)

// Backoff returns the delay after the nth failed attempt (n starts at 1).
type Backoff func(failure int) time.Duration

// Options controls how an operation is retried.
type Options struct {
	Attempts int              // Total executions, including the initial attempt.
	Wait     Backoff          // nil means no delay between attempts.
	RetryIf  func(error) bool // nil retries non-context errors.
}

// Do invokes fn up to Attempts times, stopping at success, a non-retryable
// error, or context cancellation. fn should observe ctx when possible.
// A context cancellation or deadline error is never retried, even when
// RetryIf would otherwise allow it.
func Do(ctx context.Context, opts Options, fn func(context.Context) error) error {
	if opts.Attempts < 1 {
		return errors.New("retry: Attempts must be >= 1")
	}
	if fn == nil {
		return errors.New("retry: nil function")
	}

	for attempt := 1; attempt <= opts.Attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		err := fn(ctx)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if attempt == opts.Attempts || (opts.RetryIf != nil && !opts.RetryIf(err)) {
			return err
		}

		var delay time.Duration
		if opts.Wait != nil {
			delay = opts.Wait(attempt)
		}
		if delay <= 0 {
			continue
		}

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}

	return nil // Unreachable when Attempts >= 1.
}
