// Package ratelimit provides bounded, per-client HTTP rate limiting.
// It is local to this process and is not a distributed limiter.
package ratelimit

import (
	"errors"
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

type KeyFunc func(*http.Request) string

type Config struct {
	Rate       rate.Limit
	Burst      int
	MaxEntries int
	IdleTTL    time.Duration
	Key        KeyFunc // Defaults to TCP peer IP, NOT X-Forwarded-For.
}

type bucket struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type Limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	cfg     Config
}

func New(cfg Config) (*Limiter, error) {
	if cfg.Rate <= 0 || math.IsInf(float64(cfg.Rate), 0) ||
		math.IsNaN(float64(cfg.Rate)) || cfg.Burst < 1 || cfg.MaxEntries < 1 ||
		cfg.IdleTTL <= 0 {
		return nil, errors.New("ratelimit: invalid rate, burst, capacity or idle TTL")
	}
	if cfg.Key == nil {
		cfg.Key = ClientIP
	}
	return &Limiter{cfg: cfg, buckets: make(map[string]*bucket)}, nil
}

// ClientIP uses only the actual network peer. Configure trusted-proxy logic
// explicitly when behind a reverse proxy; never trust arbitrary forwarded headers.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

// Allow denies when the key is empty or when the bounded bucket store is full.
// Existing active buckets are never evicted just to admit a new key.
func (l *Limiter) Allow(key string) bool {
	if key == "" {
		return false
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if b, ok := l.buckets[key]; ok {
		b.lastSeen = now
		return b.limiter.AllowN(now, 1)
	}
	if len(l.buckets) >= l.cfg.MaxEntries {
		l.pruneLocked(now)
		if len(l.buckets) >= l.cfg.MaxEntries {
			return false
		}
	}
	b := &bucket{limiter: rate.NewLimiter(l.cfg.Rate, l.cfg.Burst), lastSeen: now}
	l.buckets[key] = b
	return b.limiter.AllowN(now, 1)
}

// Prune removes buckets not used for IdleTTL. It can be called from a periodic job,
// but no background goroutine is started by this package.
func (l *Limiter) Prune() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.pruneLocked(time.Now())
}

func (l *Limiter) pruneLocked(now time.Time) int {
	removed := 0
	for key, b := range l.buckets {
		if now.Sub(b.lastSeen) > l.cfg.IdleTTL {
			delete(l.buckets, key)
			removed++
		}
	}
	return removed
}

// Middleware rejects excess requests with 429 and a conservative Retry-After.
func (l *Limiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.Allow(l.cfg.Key(r)) {
			seconds := math.Ceil(1.0 / float64(l.cfg.Rate))
			if seconds < 1 {
				seconds = 1
			}
			w.Header().Set("Retry-After", strconv.FormatInt(int64(seconds), 10))
			http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}
