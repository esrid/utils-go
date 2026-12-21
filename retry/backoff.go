package retry

import (
	"math/rand/v2"
	"time"
)

// Exponential doubles the delay after each failed attempt, up to max.
// With fullJitter, the actual delay is randomized in [0, delay).
// A non-positive base or max means no delay. Failure numbering begins at 1.
func Exponential(base, max time.Duration, fullJitter bool) Backoff {
	return func(failure int) time.Duration {
		if failure < 1 || base <= 0 || max <= 0 {
			return 0
		}

		delay := min(base, max)
		for i := 1; i < failure && delay < max; i++ {
			if delay > max/2 {
				delay = max // Avoid overflow and cap at max.
				break
			}
			delay *= 2
		}

		if fullJitter && delay > 1 {
			return time.Duration(rand.Int64N(int64(delay)))
		}
		return delay
	}
}
