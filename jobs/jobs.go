// Package jobs runs in-memory background tasks on a bounded worker pool.
// Pending work is lost if the process exits.
package jobs

import (
	"context"
	"errors"
	"fmt"
)

var (
	ErrClosed  = errors.New("jobs: pool closed")
	ErrFull    = errors.New("jobs: queue full")
	errNilTask = errors.New("jobs: nil task")
)

// Task should observe its context so cancellation can stop work in progress.
type Task func(context.Context) error

type job struct {
	ctx    context.Context
	task   Task
	result chan error
}

// Submit queues task without waiting for space. It returns ErrFull if the queue
// is full or ErrClosed once shutdown begins. On success the buffered result
// receives one error (nil on success) and closes, even if nobody reads it.
// Canceling ctx before execution skips the task and reports ctx.Err().
func (p *Pool) Submit(ctx context.Context, task Task) (<-chan error, error) {
	if task == nil {
		return nil, errNilTask
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case <-p.closed:
		return nil, ErrClosed
	default:
	}
	result := make(chan error, 1)
	select {
	case p.queue <- job{ctx, task, result}:
		return result, nil
	default:
		return nil, ErrFull
	}
}

// Convert a task panic into a result so the worker can serve the next job.
func (j job) run() (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("jobs: task panicked: %v", v)
		}
	}()
	if err := j.ctx.Err(); err != nil {
		return err
	}
	return j.task(j.ctx)
}
