package jobs

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func newPool(t *testing.T, workers, size int) *Pool {
	t.Helper()
	p, err := New(workers, size)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func submit(t *testing.T, p *Pool, ctx context.Context, task Task) <-chan error {
	t.Helper()
	result, err := p.Submit(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestValidation(t *testing.T) {
	for _, args := range [][2]int{{0, 1}, {1, 0}, {-1, 1}, {1, -1}} {
		if _, err := New(args[0], args[1]); err == nil {
			t.Fatalf("New%v succeeded", args)
		}
	}
	p := newPool(t, 1, 1)
	if _, err := p.Submit(t.Context(), nil); err == nil {
		t.Fatal("accepted nil task")
	}
	if err := p.Every(t.Context(), time.Second, nil); err == nil {
		t.Fatal("scheduled nil task")
	}
	if err := p.Every(t.Context(), 0, func(context.Context) error { return nil }); err == nil {
		t.Fatal("accepted zero interval")
	}
}

func TestBoundsAndDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPool(t, 2, 1)
		ctx := t.Context()
		release := make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		started := make(chan struct{}, 2)
		block := func(context.Context) error { started <- struct{}{}; <-release; return nil }
		for range 2 {
			submit(t, p, ctx, block) // Unread results must not block shutdown.
			<-started
		}
		want := errors.New("failed")
		task := func(context.Context) error { return want }
		result := submit(t, p, ctx, task)
		if _, err := p.Submit(ctx, task); err != ErrFull {
			t.Fatalf("got %v, want ErrFull", err)
		}
		done := make(chan struct{})
		go func() { p.Close(); close(done) }()
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("Close returned before tasks finished")
		default:
		}
		if _, err := p.Submit(ctx, task); err != ErrClosed {
			t.Fatalf("got %v, want ErrClosed", err)
		}
		unblock()
		<-done
		if err := <-result; err != want {
			t.Fatalf("got %v, want %v", err, want)
		}
		if _, ok := <-result; ok {
			t.Fatal("result channel still open")
		}
	})
}

func TestCancellation(t *testing.T) {
	p := newPool(t, 1, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	running := submit(t, p, ctx, func(ctx context.Context) error { close(started); <-ctx.Done(); return ctx.Err() })
	<-started
	task := func(context.Context) error { t.Error("ran canceled task"); return nil }
	queued := submit(t, p, ctx, task)
	cancel()
	if _, err := p.Submit(ctx, task); err != context.Canceled {
		t.Fatalf("submit: %v", err)
	}
	for _, result := range []<-chan error{running, queued} {
		if err := <-result; err != context.Canceled {
			t.Fatalf("got %v, want cancellation", err)
		}
	}
}

func TestPanicKeepsWorkerAlive(t *testing.T) {
	p := newPool(t, 1, 1)
	if err := <-submit(t, p, t.Context(), func(context.Context) error { panic("boom") }); err == nil {
		t.Fatal("panic reported success")
	}
	if err := <-submit(t, p, t.Context(), func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestEvery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPool(t, 2, 1)
		start := time.Now()
		want := errors.New("stop")
		calls := 0
		err := p.Every(t.Context(), time.Second, func(context.Context) error {
			calls++
			if calls == 2 {
				return want
			}
			time.Sleep(3 * time.Second)
			return nil
		})
		if err != want || calls != 2 || time.Since(start) != 5*time.Second {
			t.Fatalf("err=%v calls=%d elapsed=%v", err, calls, time.Since(start))
		}
	})
}

func TestEverySkipsFullQueueAndStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPool(t, 1, 1)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		submit(t, p, ctx, func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
		synctest.Wait()
		noop := func(context.Context) error { return nil }
		submit(t, p, ctx, noop)
		done := make(chan error, 1)
		go func() { done <- p.Every(ctx, time.Second, noop) }()
		time.Sleep(2 * time.Second)
		cancel()
		if err := <-done; err != context.Canceled {
			t.Fatalf("got %v, want cancellation", err)
		}
		go func() { done <- p.Every(t.Context(), time.Hour, noop) }()
		synctest.Wait()
		p.Close()
		if err := <-done; err != ErrClosed {
			t.Fatalf("got %v, want ErrClosed", err)
		}
	})
}
