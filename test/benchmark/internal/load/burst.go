package load

import (
	"context"
	"errors"
	"sync"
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
	if window <= 0 || len(s.urls) == 0 || len(s.urls[0]) == 0 || s.concurrency < 1 {
		return Result{}, errors.New("invalid burst configuration")
	}
	n := len(s.urls[0])
	for _, row := range s.urls {
		if len(row) != n {
			return Result{}, errors.New("burst requires identical signal populations across replicas")
		}
	}

	partials := make([]*Result, min(n, s.concurrency))
	for i := range partials {
		partials[i] = &Result{Burst: &BurstStats{}, Replicas: make([]int64, len(s.urls)), failures: make(map[string]int64)}
	}
	var connections connectionCounts
	ctx = connections.trace(ctx)
	before := readProcessUsage()
	var next atomic.Int64
	var workers sync.WaitGroup
	timeline := &completionTimeline{counts: make(map[int]int64), start: time.Now()}
	for _, part := range partials {
		workers.Go(func() { s.sendBurst(ctx, window, timeline, &next, part) })
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	result := combineResults(partials, len(s.urls), time.Since(timeline.start), timeline, connections.clientStats(before))
	stats := &BurstStats{}
	for _, part := range partials {
		b := part.Burst
		stats.Started += b.Started
		stats.Acknowledged += b.Acknowledged
		stats.LastStart = max(stats.LastStart, b.LastStart)
		stats.MaxLag = max(stats.MaxLag, b.MaxLag)
	}
	stats.Drain = max(0, result.Elapsed-window)
	stats.Tail = result.Elapsed - stats.LastStart
	result.Burst = stats
	return result, nil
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
		if delay := time.Until(timeline.start.Add(offset)); delay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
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
