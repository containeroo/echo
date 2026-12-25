package load

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/config"
)

// sessionRequest initializes the remote load worker once.
type sessionRequest struct {
	// URLs contains complete ping targets in listener order.
	URLs [][]string
	// Concurrency bounds the number of HTTP workers.
	Concurrency int
}

// phaseRequest selects a drained measurement phase.
type phaseRequest struct {
	// Burst selects a fixed population instead of random traffic.
	Burst bool
	// Duration bounds admission of new requests.
	Duration time.Duration
	// Seed makes signal selection reproducible.
	Seed uint64
	// Timeline enables per-second completion counts.
	Timeline bool
}

// phaseResponse preserves the private histogram and failures across the process boundary.
type phaseResponse struct {
	// Result contains the public phase measurements.
	Result
	// Failures contains bounded failure categories.
	Failures map[string]int64
	// Histogram contains all successful latency buckets.
	Histogram [latencyBuckets]int64
}

// ServeSession executes sequential phases over a private JSON stream, without Docker privileges.
func ServeSession(ctx context.Context, input io.Reader, output io.Writer) error {
	decoder, encoder := json.NewDecoder(input), json.NewEncoder(output)
	var init sessionRequest

	if err := decoder.Decode(&init); err != nil {
		return err
	}

	if err := init.validate(); err != nil {
		return err
	}

	session := NewSession(init.URLs, init.Concurrency)
	defer session.Close() // nolint:errcheck

	if err := encoder.Encode(true); err != nil {
		return err
	}

	for ctx.Err() == nil {
		var phase phaseRequest

		err := decoder.Decode(&phase)
		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return err
		}

		if err := servePhase(ctx, session, encoder, phase); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// validate rejects incomplete initialization before allocating workers.
func (r sessionRequest) validate() error {
	if r.Concurrency < 1 || r.Concurrency > config.MaxConcurrency || len(r.URLs) == 0 {
		return errors.New("invalid load session configuration")
	}
	for _, urls := range r.URLs {
		if len(urls) == 0 {
			return errors.New("empty load targets")
		}
	}
	return nil
}

// servePhase writes the complete drained result or reports a protocol error.
func servePhase(ctx context.Context, session Session, encoder *json.Encoder, phase phaseRequest) error {
	if phase.Duration <= 0 {
		return errors.New("load phase duration must be positive")
	}

	result, err := executePhase(ctx, session, phase)
	if err != nil {
		return err
	}

	return encoder.Encode(phaseResponse{
		Result:    result,
		Failures:  result.failures,
		Histogram: result.histogram,
	})
}

// executePhase selects the requested workload without handling the wire format.
func executePhase(ctx context.Context, session Session, phase phaseRequest) (Result, error) {
	if phase.Burst {
		return session.Burst(ctx, phase.Duration)
	}
	return session.Measure(ctx, phase.Duration, phase.Seed, phase.Timeline)
}
