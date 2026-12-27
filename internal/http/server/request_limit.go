package server

import (
	"net/http"
	"sync"
	"time"
)

// ingestionRetryAfter specifies the minimum retry delay in seconds.
const ingestionRetryAfter = "1"

// requestLimiter bounds admissions across routes sharing a listener.
type requestLimiter struct {
	// mu guards the token bucket.
	mu sync.Mutex
	// rate is the allowed requests per second, or zero to disable rate limiting.
	rate float64
	// tokens stores the available burst capacity.
	tokens float64
	// last records the last token refill.
	last time.Time
	// concurrency bounds concurrent requests when configured.
	concurrency concurrencyLimiter
}

// newRequestLimiter initializes optional per-process rate and concurrency limits.
func newRequestLimiter(rate, concurrency int) *requestLimiter {
	l := &requestLimiter{
		rate:        float64(rate),
		tokens:      float64(rate),
		last:        time.Now(),
		concurrency: newConcurrencyLimiter(concurrency),
	}

	return l
}

// refill replenishes the token bucket while the caller holds mu.
func (l *requestLimiter) refill(now time.Time) {
	// Requests may acquire the lock out of timestamp order.
	if !now.After(l.last) {
		return
	}

	elapsed := now.Sub(l.last).Seconds()
	tokens := elapsed * l.rate

	// Allow bursts of up to one second's worth of requests.
	l.tokens = min(l.rate, l.tokens+tokens)
	l.last = now
}

// admitRate consumes a token from the bucket.
func (l *requestLimiter) admitRate(now time.Time) bool {
	if l.rate == 0 {
		return true
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.refill(now)

	if l.tokens < 1 {
		return false
	}

	l.tokens--

	return true
}

// wrap applies the status rate limit after acquiring a concurrency slot.
func (l *requestLimiter) wrap(next http.Handler) http.Handler {
	if l.rate == 0 {
		return l.concurrency.wrap(next)
	}

	return l.concurrency.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.admitRate(time.Now()) {
			w.Header().Set("Retry-After", ingestionRetryAfter)
			http.Error(w, "Request rate limit exceeded", http.StatusTooManyRequests)
			return
		}

		next.ServeHTTP(w, r)
	}))
}
