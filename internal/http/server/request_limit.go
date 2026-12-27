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
	// active bounds concurrent requests when configured.
	active chan struct{}
}

// newRequestLimiter initializes optional per-process rate and concurrency limits.
func newRequestLimiter(rate, concurrency int) *requestLimiter {
	l := &requestLimiter{
		rate:   float64(rate),
		tokens: float64(rate),
		last:   time.Now(),
	}

	if concurrency > 0 {
		l.active = make(chan struct{}, concurrency)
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

// wrap rejects excess requests before they reach a database-backed handler.
func (l *requestLimiter) wrap(next http.Handler) http.Handler {
	if l.rate == 0 && l.active == nil {
		return next
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Acquire a concurrency slot without waiting for capacity.
		if l.active != nil {
			select {
			case l.active <- struct{}{}:
				defer func() { <-l.active }()
			default:
				w.Header().Set("Retry-After", ingestionRetryAfter)
				http.Error(w, "Request capacity temporarily exhausted", http.StatusServiceUnavailable)
				return
			}
		}

		// Check concurrency first so capacity rejections do not consume tokens.
		if l.rate != 0 && !l.admitRate(time.Now()) {
			w.Header().Set("Retry-After", ingestionRetryAfter)
			http.Error(w, "Request rate limit exceeded", http.StatusTooManyRequests)
			return
		}

		next.ServeHTTP(w, r)
	})
}
