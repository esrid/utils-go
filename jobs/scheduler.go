package jobs

import (
	"context"
	"errors"
	"time"
)

// Every waits interval before the first run and after each completed run.
// It skips a run if the queue is full. Every blocks until the task fails,
// ctx is canceled, or the pool closes (ErrClosed). An accepted run can
// outlive Every and follows the same cancellation rules as Submit.
func (p *Pool) Every(ctx context.Context, interval time.Duration, task Task) error {
	if interval <= 0 {
		return errors.New("jobs: interval must be positive")
	}
	if task == nil {
		return errNilTask
	}

	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.closed:
			return ErrClosed
		case <-timer.C:
		}
		result, err := p.Submit(ctx, task)
		if err != nil && err != ErrFull {
			return err
		}
		if err == nil {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-p.closed:
				return ErrClosed
			case err := <-result:
				if err != nil {
					return err
				}
			}
		}
		timer.Reset(interval)
	}
}
