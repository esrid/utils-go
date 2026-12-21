package jobs

import (
	"errors"
	"sync"
)

// Pool is safe for concurrent use. Create it with New.
type Pool struct {
	mu      sync.Mutex // Serializes submissions with closing the queue.
	queue   chan job
	closed  chan struct{}
	workers sync.WaitGroup
}

// New starts workers goroutines with room for queueSize waiting tasks.
// Both arguments must be positive. Call Close when finished.
func New(workers, queueSize int) (*Pool, error) {
	if workers < 1 || queueSize < 1 {
		return nil, errors.New("jobs: workers and queue size must be positive")
	}
	p := &Pool{queue: make(chan job, queueSize), closed: make(chan struct{})}
	for range workers {
		p.workers.Go(p.work)
	}
	return p, nil
}

func (p *Pool) work() {
	for j := range p.queue {
		j.result <- j.run()
		close(j.result)
	}
}

// Close stops submissions and waits for all accepted tasks to finish.
// It is safe to call repeatedly. Calling Close from a task on this pool
// would deadlock because Close waits for that task too.
func (p *Pool) Close() {
	p.mu.Lock()
	select {
	case <-p.closed:
	default:
		close(p.closed)
		close(p.queue)
	}
	p.mu.Unlock()
	p.workers.Wait()
}
