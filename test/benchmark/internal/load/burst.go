package load

import (
	"context"
	"errors"
	"sync/atomic"
	"time"
)

// BurstStats records dispatch, completion and readiness relative to the burst window.
type BurstStats struct {
	ReadyAfterDrain time.Duration `json:"ready_after_drain_ns"`   // Management probe time after the load worker returned.
	Started         int64         `json:"started_in_window"`      // Includes requests that later failed.
	Acknowledged    int64         `json:"acknowledged_in_window"` // Successful responses before the deadline.
	LastStart       time.Duration `json:"last_start_ns"`          // Offset of the last dispatch.
	MaxLag          time.Duration `json:"max_start_lag_ns"`       // Longest wait past a scheduled start.
	Drain           time.Duration `json:"drain_ns"`               // Time past the window until all requests returned.
	Tail            time.Duration `json:"tail_ns"`                // Time from last dispatch to final response.
}

// Burst assigns each signal a fixed arrival time, even when all workers are busy.
func (s *localSession) Burst(ctx context.Context, window time.Duration) (Result, error) {
	if err := s.validateBurst(window); err != nil {
		return Result{}, err
	}
	n := len(s.urls[0])

	partials := make([]*Result, min(n, s.concurrency))
	for i := range partials {
		partials[i] = newWorkerResult(len(s.urls))
		partials[i].Burst = &BurstStats{}
	}
	phase, ctx := beginPhase(ctx, true)
	var next atomic.Int64
	runWorkers(len(partials), func(worker int) {
		s.sendBurst(ctx, window, phase.timeline, &next, partials[worker])
	})
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	result := phase.finish(partials, len(s.urls))
	result.Burst = summarizeBurst(partials, result.Elapsed, window)
	return result, nil
}

// validateBurst checks the fixed arrival population before starting workers.
func (s *localSession) validateBurst(window time.Duration) error {
	if window <= 0 || s.concurrency < 1 {
		return errors.New("invalid burst configuration")
	}
	if len(s.urls) == 0 || len(s.urls[0]) == 0 {
		return errors.New("invalid burst configuration")
	}
	n := len(s.urls[0])
	for _, row := range s.urls {
		if len(row) != n {
			return errors.New("burst requires identical signal populations across replicas")
		}
	}
	return nil
}

// summarizeBurst merges dispatch statistics after all workers have drained.
func summarizeBurst(partials []*Result, elapsed, window time.Duration) *BurstStats {
	stats := &BurstStats{}
	for _, part := range partials {
		b := part.Burst
		stats.Started += b.Started
		stats.Acknowledged += b.Acknowledged
		stats.LastStart = max(stats.LastStart, b.LastStart)
		stats.MaxLag = max(stats.MaxLag, b.MaxLag)
	}
	stats.Drain = max(0, elapsed-window)
	stats.Tail = elapsed - stats.LastStart
	return stats
}

// sendBurst drains late arrivals instead of dropping them when concurrency is exhausted.
func (s *localSession) sendBurst(ctx context.Context, window time.Duration, timeline *completionTimeline, next *atomic.Int64, part *Result) {
	var bucket completionBucket
	defer func() { timeline.add(bucket) }()
	n := len(s.urls[0])
	stats := part.Burst
	for ctx.Err() == nil {
		i := int(next.Add(1) - 1)
		if i >= n {
			return
		}
		offset := time.Duration(float64(window) * float64(i) / float64(n))
		if !waitForArrival(ctx, timeline.start.Add(offset)) {
			return
		}
		replica := i % len(s.urls)
		sent := time.Now()
		stats.LastStart = sent.Sub(timeline.start)
		stats.MaxLag = max(stats.MaxLag, stats.LastStart-offset)
		if stats.LastStart < window {
			stats.Started++
		}

		failure := ping(ctx, s.client, s.urls[replica][i])
		finished := time.Now()
		if failure != "" {
			part.failures[failure]++
			continue
		}
		if finished.Sub(timeline.start) < window {
			stats.Acknowledged++
		}
		part.Replicas[replica]++
		part.recordSuccess(finished.Sub(sent))
		bucket.record(timeline, finished)
	}
}

// waitForArrival waits until a scheduled dispatch or cancellation.
func waitForArrival(ctx context.Context, arrival time.Time) bool {
	delay := time.Until(arrival)
	if delay <= 0 {
		return true
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
