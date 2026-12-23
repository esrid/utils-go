package session

import (
	"context"
	"errors"
	"maps"
	"sync"
	"time"
)

var ErrStoreFull = errors.New("session: memory store at capacity")

// Record is server-side session data. Never put this data in a cookie.
type Record struct {
	UserID    string
	ExpiresAt time.Time
}

// Store holds SHA-256 token digests, not plaintext bearer tokens.
// A persistent store is required for multiple instances and restart survival.
type Store interface {
	Put(context.Context, [32]byte, Record) error
	Get(context.Context, [32]byte) (Record, bool, error)
	Delete(context.Context, [32]byte) error
}

// MemoryStore is safe for concurrent use in a single process.
// Capacity is bounded; expired records are pruned on Put when needed.
type MemoryStore struct {
	mu      sync.Mutex
	records map[[32]byte]Record
	max     int
}

func NewMemoryStore(maxEntries int) (*MemoryStore, error) {
	if maxEntries <= 0 {
		return nil, errors.New("session: max entries must be positive")
	}
	return &MemoryStore{records: make(map[[32]byte]Record), max: maxEntries}, nil
}

func (s *MemoryStore) Put(ctx context.Context, key [32]byte, record Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if record.UserID == "" || !record.ExpiresAt.After(time.Now()) {
		return errors.New("session: invalid record")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.records[key]; !found && len(s.records) >= s.max {
		now := time.Now()
		maps.DeleteFunc(s.records, func(_ [32]byte, r Record) bool { return !now.Before(r.ExpiresAt) })
		if len(s.records) >= s.max {
			return ErrStoreFull
		}
	}
	s.records[key] = record
	return nil
}

func (s *MemoryStore) Get(ctx context.Context, key [32]byte) (Record, bool, error) {
	if err := ctx.Err(); err != nil {
		return Record{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[key]
	if ok && !time.Now().Before(record.ExpiresAt) {
		delete(s.records, key)
		return Record{}, false, nil
	}
	return record, ok, nil
}

func (s *MemoryStore) Delete(ctx context.Context, key [32]byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.records, key)
	s.mu.Unlock()
	return nil
}
