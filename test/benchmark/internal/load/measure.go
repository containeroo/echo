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
	start := time.Now()
	deadline := start.Add(duration)
	partials := make([]*Result, concurrency)

	var workers sync.WaitGroup
	for worker := range concurrency {
		workers.Go(func() {
			partials[worker] = sendPings(ctx, client, urls, deadline, seed, uint64(worker))
		})
	}
	workers.Wait()

	combined := Result{
		Replicas: make([]int64, len(urls)),
		failures: make(map[string]int64),
		Elapsed:  time.Since(start),
	}
	for _, partial := range partials {
		combined.merge(partial)
		for i, count := range partial.Replicas {
			combined.Replicas[i] += count
		}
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
) *Result {
	rng := rand.New(rand.NewPCG(seed, worker))
	replica := int(worker % uint64(len(urls)))
	stats := &Result{
		Replicas: make([]int64, len(urls)),
		failures: make(map[string]int64),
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
		stats.recordSuccess(time.Since(start))
	}
	return stats
}
