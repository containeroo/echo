package load

import (
	"context"
	"sync"
	"time"
)

// phaseMeasurement owns observations shared by the workers of one phase.
type phaseMeasurement struct {
	connections connectionCounts    // HTTP connection observations.
	before      processUsage        // Process usage before admission starts.
	start       time.Time           // Monotonic phase start.
	timeline    *completionTimeline // Optional completion counts.
}

// beginPhase installs tracing and captures the measurement start.
func beginPhase(ctx context.Context, collectTimeline bool) (*phaseMeasurement, context.Context) {
	p := &phaseMeasurement{}
	ctx = p.connections.trace(ctx)
	p.before = readProcessUsage()
	p.start = time.Now()
	if collectTimeline {
		p.timeline = &completionTimeline{start: p.start, counts: make(map[int]int64)}
	}
	return p, ctx
}

// finish collects observations after all admitted requests have drained.
func (p *phaseMeasurement) finish(partials []*Result, replicas int) Result {
	return combineResults(partials, replicas, time.Since(p.start), p.timeline, p.connections.clientStats(p.before))
}

// runWorkers starts the requested workers and waits for every worker to finish.
func runWorkers(count int, run func(int)) {
	var workers sync.WaitGroup
	for worker := range count {
		workers.Go(func() { run(worker) })
	}
	workers.Wait()
}

// newWorkerResult allocates counters owned exclusively by one worker.
func newWorkerResult(replicas int) *Result {
	return &Result{Replicas: make([]int64, replicas), failures: make(map[string]int64)}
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
