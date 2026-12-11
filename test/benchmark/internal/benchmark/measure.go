package benchmark

import (
	"context"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"
)

// measure runs closed-loop workers until the admission deadline and drains in-flight requests.
func measure(ctx context.Context, client *http.Client, urls []string, concurrency int, duration time.Duration, seed uint64) result {
	start := time.Now()
	deadline := start.Add(duration)
	partials := make([]*result, concurrency)

	var workers sync.WaitGroup
	for worker := range concurrency {
		workers.Go(func() {
			partials[worker] = sendPings(ctx, client, urls, deadline, seed, uint64(worker))
		})
	}
	workers.Wait()

	combined := result{failures: make(map[string]int64), elapsed: time.Since(start)}
	for _, partial := range partials {
		combined.merge(partial)
	}
	return combined
}

// sendPings chooses signals uniformly and keeps at most one request in flight per worker.
func sendPings(ctx context.Context, client *http.Client, urls []string, deadline time.Time, seed, worker uint64) *result {
	rng := rand.New(rand.NewPCG(seed, worker))
	stats := &result{failures: make(map[string]int64)}
	for ctx.Err() == nil && time.Now().Before(deadline) {
		start := time.Now()
		failure := ping(ctx, client, urls[rng.IntN(len(urls))])
		if failure != "" {
			stats.failures[failure]++
			continue
		}
		stats.recordSuccess(time.Since(start))
	}
	return stats
}
