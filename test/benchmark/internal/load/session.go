package load

import (
	"context"
	"net/http"
	"time"
)

// Session keeps HTTP connections alive across warmup and measurement.
type Session interface {
	Burst(ctx context.Context, window time.Duration) (Result, error)
	Measure(ctx context.Context, duration time.Duration, seed uint64, timeline bool) (Result, error)
	Close() error
}

// localSession runs both phases using a shared HTTP client.
type localSession struct {
	// client owns persistent connections.
	client *http.Client
	// urls contains targets grouped by replica.
	urls [][]string
	// concurrency bounds simultaneous requests.
	concurrency int
}

// NewSession constructs a host-side load session.
func NewSession(urls [][]string, concurrency int) Session {
	return &localSession{
		client:      NewClient(concurrency),
		urls:        urls,
		concurrency: concurrency,
	}
}

// Measure runs one drained phase with the existing connections.
func (s *localSession) Measure(ctx context.Context, duration time.Duration, seed uint64, timeline bool) (Result, error) {
	return measure(ctx, s.client, s.urls, s.concurrency, duration, seed, timeline), nil
}

// Close releases idle HTTP connections.
func (s *localSession) Close() error {
	s.client.CloseIdleConnections()
	return nil
}
