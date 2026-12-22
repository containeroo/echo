package load

import (
	"context"
	"math/rand/v2"
	"net/http"
	"sync"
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
	var connections connectionCounts
	ctx = connections.trace(ctx)
	before := readProcessUsage()
	start := time.Now()
	var timeline *completionTimeline
	if collectTimeline {
		timeline = &completionTimeline{start: start, counts: make(map[int]int64)}
	}
	deadline := start.Add(duration)
	partials := make([]*Result, concurrency)

	var workers sync.WaitGroup
	for worker := range concurrency {
		workers.Go(func() {
			partials[worker] = sendPings(ctx, client, urls, deadline, seed, uint64(worker), timeline)
		})
	}
	workers.Wait()

	return combineResults(partials, len(urls), time.Since(start), timeline, connections.clientStats(before))
}

// combineResults merges worker-local histograms after all HTTP calls return.
func combineResults(partials []*Result, replicas int, elapsed time.Duration, timeline *completionTimeline, client *ClientStats) Result {
	combined := Result{
		Replicas: make([]int64, replicas),
		failures: make(map[string]int64),
		Elapsed:  elapsed,
		Client:   client,
	}
	for _, partial := range partials {
		combined.merge(partial)
		for i, count := range partial.Replicas {
			combined.Replicas[i] += count
		}
	}
	if timeline != nil {
		combined.StartedAt = timeline.start
		combined.SuccessfulPerSecond = timeline.samples(combined.Elapsed)
	}
	return combined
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
	stats := &Result{
		Replicas: make([]int64, len(urls)),
		failures: make(map[string]int64),
	}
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
