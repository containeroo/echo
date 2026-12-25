package load

import (
	"context"
	"math/rand/v2"
	"net/http"
	"time"
)

// Measure runs closed-loop workers until the admission deadline and drains in-flight requests.
func Measure(
	ctx context.Context,
	client *http.Client,
	urls [][]string,
	concurrency int,
	duration time.Duration,
	seed uint64,
) Result {
	return measure(ctx, client, urls, concurrency, duration, seed, false)
}

// MeasureWithTimeline records per-second completions for diagnostic runs.
func MeasureWithTimeline(ctx context.Context, client *http.Client, urls [][]string, concurrency int, duration time.Duration, seed uint64) Result {
	return measure(ctx, client, urls, concurrency, duration, seed, true)
}

// measure runs the workers with optional completion timeline accounting.
func measure(ctx context.Context, client *http.Client, urls [][]string, concurrency int, duration time.Duration, seed uint64, collectTimeline bool) Result {
	phase, ctx := beginPhase(ctx, collectTimeline)
	deadline := phase.start.Add(duration)
	partials := make([]*Result, concurrency)

	runWorkers(concurrency, func(worker int) {
		partials[worker] = sendPings(ctx, client, urls, deadline, seed, uint64(worker), phase.timeline)
	})

	return phase.finish(partials, len(urls))
}

// sendPings chooses signals uniformly and keeps at most one request in flight per worker.
func sendPings(
	ctx context.Context,
	client *http.Client,
	urls [][]string,
	deadline time.Time,
	seed,
	worker uint64,
	timeline *completionTimeline,
) *Result {
	rng := rand.New(rand.NewPCG(seed, worker))
	replica := int(worker % uint64(len(urls)))
	stats := newWorkerResult(len(urls))
	var bucket completionBucket
	if timeline != nil {
		defer func() { timeline.add(bucket) }()
	}
	for ctx.Err() == nil && time.Now().Before(deadline) {
		start := time.Now()
		targets := urls[replica]
		current := replica
		replica = (replica + 1) % len(urls)
		failure := ping(ctx, client, targets[rng.IntN(len(targets))])
		if failure != "" {
			stats.failures[failure]++
			continue
		}
		stats.Replicas[current]++
		finished := time.Now()
		stats.recordSuccess(finished.Sub(start))
		if timeline != nil {
			bucket.record(timeline, finished)
		}
	}
	return stats
}
