package server

import "net/http"

// concurrencyLimiter bounds in-flight requests across handlers sharing its slots.
type concurrencyLimiter struct {
	// active holds one slot for each admitted request.
	active chan struct{}
}

// newConcurrencyLimiter creates an optional non-blocking admission limit.
func newConcurrencyLimiter(limit int) concurrencyLimiter {
	if limit <= 0 {
		return concurrencyLimiter{}
	}

	return concurrencyLimiter{
		active: make(chan struct{}, limit),
	}
}

// wrap rejects excess requests without waiting for a slot.
func (l concurrencyLimiter) wrap(next http.Handler) http.Handler {
	if l.active == nil {
		return next
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case l.active <- struct{}{}:
			defer func() { <-l.active }()
		default:
			w.Header().Set("Retry-After", ingestionRetryAfter)
			http.Error(w, "Request capacity temporarily exhausted", http.StatusServiceUnavailable)
			return
		}

		next.ServeHTTP(w, r)
	})
}
