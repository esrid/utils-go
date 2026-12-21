package retry

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDoEventuallySucceeds(t *testing.T) {
	calls := 0
	err := Do(context.Background(), Options{Attempts: 3}, func(context.Context) error {
		calls++
		if calls < 3 {
			return errors.New("temporary")
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Fatalf("err=%v calls=%d, want nil and 3", err, calls)
	}
}

func TestDoStopsOnRejectedError(t *testing.T) {
	fatal := errors.New("fatal")
	calls := 0
	err := Do(context.Background(), Options{
		Attempts: 5,
		RetryIf: func(err error) bool {
			return !errors.Is(err, fatal)
		},
	}, func(context.Context) error {
		calls++
		return fatal
	})
	if !errors.Is(err, fatal) || calls != 1 {
		t.Fatalf("err=%v calls=%d, want fatal and 1", err, calls)
	}
}

func TestDoDoesNotRetryContextError(t *testing.T) {
	for _, contextErr := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(contextErr.Error(), func(t *testing.T) {
			calls := 0
			err := Do(context.Background(), Options{Attempts: 5}, func(context.Context) error {
				calls++
				return contextErr
			})
			if !errors.Is(err, contextErr) || calls != 1 {
				t.Fatalf("err=%v calls=%d, want %v and 1", err, calls, contextErr)
			}
		})
	}
}

func TestDoCanceledBeforeFirstAttempt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := Do(ctx, Options{Attempts: 3}, func(context.Context) error {
		t.Fatal("should not invoke fn")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}

func TestDoCancellationDuringWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	err := Do(ctx, Options{
		Attempts: 3,
		Wait:     Exponential(time.Hour, time.Hour, false),
	}, func(context.Context) error {
		calls++
		cancel()
		return errors.New("transient")
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("err=%v calls=%d, want canceled and 1", err, calls)
	}
}

func TestDoBadOptions(t *testing.T) {
	if err := Do(context.Background(), Options{}, func(context.Context) error { return nil }); err == nil {
		t.Fatal("expected invalid Attempts error")
	}
	if err := Do(context.Background(), Options{Attempts: 1}, nil); err == nil {
		t.Fatal("expected nil fn error")
	}
}

func TestExponentialCaps(t *testing.T) {
	wait := Exponential(time.Second, 3*time.Second, false)
	for n, want := range []time.Duration{time.Second, 2 * time.Second, 3 * time.Second, 3 * time.Second} {
		if got := wait(n + 1); got != want {
			t.Fatalf("attempt %d: got %v, want %v", n+1, got, want)
		}
	}
	if wait(0) != 0 {
		t.Fatal("failure numbering starts at 1")
	}
}

func TestExponentialJitterBounds(t *testing.T) {
	wait := Exponential(time.Millisecond, time.Second, true)
	for i := 0; i < 200; i++ {
		got := wait(1)
		if got < 0 || got >= time.Millisecond {
			t.Fatalf("got %v outside [0, 1ms)", got)
		}
	}
}

func TestExponentialInvalidDurations(t *testing.T) {
	if got := Exponential(0, time.Second, true)(1); got != 0 {
		t.Fatalf("got %v for zero base", got)
	}
	if got := Exponential(time.Second, 0, true)(1); got != 0 {
		t.Fatalf("got %v for zero max", got)
	}
}
