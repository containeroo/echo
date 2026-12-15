package server

import (
	"net/http"
	"sync"
	"time"
)

// pingLimiter bounds admissions across all ping routes on one process.
type pingLimiter struct {
	// mu guards the token bucket.
	mu sync.Mutex
	// rate is the allowed requests per second, or zero to disable rate limiting.
	rate float64
	// tokens stores the available burst capacity.
	tokens float64
	// last records the last token refill.
	last time.Time
	// active bounds concurrent requests when configured.
	active chan struct{}
}

// newPingLimiter initializes optional per-process rate and concurrency limits.
func newPingLimiter(rate, concurrency int) *pingLimiter {
	l := &pingLimiter{
		rate:   float64(rate),
		tokens: float64(rate),
		last:   time.Now(),
	}

	if concurrency > 0 {
		l.active = make(chan struct{}, concurrency)
	}

	return l
}

// admitRate consumes a token from a one-second burst bucket.
func (l *pingLimiter) admitRate(now time.Time) bool {
	if l.rate == 0 {
		return true
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	// Requests may reach the lock in a different order than their timestamps.
	if now.After(l.last) {
		l.tokens = min(l.rate, l.tokens+now.Sub(l.last).Seconds()*l.rate)
		l.last = now
	}

	if l.tokens < 1 {
		return false
	}
	l.tokens--

	return true
}

// wrap rejects excess requests before they enter a reporting transaction.
func (l *pingLimiter) wrap(next http.Handler) http.Handler {
	if l.rate == 0 && l.active == nil {
		return next
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l.active != nil {
			select {
			case l.active <- struct{}{}:
				defer func() { <-l.active }()
			default:
				w.Header().Set("Retry-After", "1")
				http.Error(w, "Ping capacity temporarily exhausted", http.StatusServiceUnavailable)
				return
			}
		}

		if l.rate != 0 && !l.admitRate(time.Now()) {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "Ping rate limit exceeded", http.StatusTooManyRequests)
			return
		}

		next.ServeHTTP(w, r)
	})
}
