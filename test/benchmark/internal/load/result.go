package load

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"time"
)

const (
	// latencyResolution controls the precision of the bounded latency histogram.
	latencyResolution = time.Millisecond
	// latencyBuckets includes an overflow bucket for delayed requests.
	latencyBuckets = int(requestTimeout/latencyResolution) + 1
	// secondsPerDay converts measured throughput into a daily equivalent.
	secondsPerDay = 24 * 60 * 60
)

// Result accumulates outcomes and successful request latency without retaining individual samples.
type Result struct {
	// Burst records dispatch and drain timing.
	Burst *BurstStats
	// Client contains diagnostics from the process executing the HTTP workload.
	Client *ClientStats
	// Replicas counts HTTP acknowledgements per application listener.
	Replicas []int64
	// Successful counts complete HTTP 200 OK responses with Echo's acknowledgement body.
	Successful int64
	// failures counts unsuccessful responses by status or transport error.
	failures map[string]int64
	// histogram holds successful request latencies rounded up to milliseconds.
	histogram [latencyBuckets]int64
	// Elapsed includes draining requests admitted before the phase deadline.
	Elapsed time.Duration
	// StartedAt records the admission start for optional timeline diagnostics.
	StartedAt time.Time
	// SuccessfulPerSecond counts acknowledged completions by elapsed second, including drain.
	SuccessfulPerSecond []int64
}

// recordSuccess adds an acknowledged request to the latency histogram.
func (r *Result) recordSuccess(elapsed time.Duration) {
	r.Successful++
	bucket := min(int((elapsed+latencyResolution-1)/latencyResolution), latencyBuckets-1)
	r.histogram[bucket]++
}

// merge combines the outcomes and latency histogram of one worker.
func (r *Result) merge(partial *Result) {
	r.Successful += partial.Successful
	for key, count := range partial.failures {
		r.failures[key] += count
	}
	for i, count := range partial.histogram {
		r.histogram[i] += count
	}
}

// Failed returns the total number of unsuccessful requests.
func (r *Result) Failed() int64 {
	var total int64
	for _, count := range r.failures {
		total += count
	}
	return total
}

// PercentileMillis returns the upper millisecond bucket for the nearest-rank percentile.
func (r *Result) PercentileMillis(percent int64) float64 {
	if r.Successful == 0 {
		return 0
	}

	rank := (r.Successful*percent + 99) / 100
	var cumulative int64

	for i, count := range r.histogram {
		cumulative += count
		if cumulative >= rank {
			return float64(i)
		}
	}
	return 0
}

// percentile formats the upper latency bucket, including its overflow marker.
func (r *Result) percentile(percent int64) string {
	if r.Successful == 0 {
		return "n/a"
	}
	bucket := r.PercentileMillis(percent)
	if bucket == float64(latencyBuckets-1) {
		return ">=10s"
	}
	return (time.Duration(bucket) * latencyResolution).String()
}

// PrintFailures reports error categories deterministically.
func (r *Result) PrintFailures(output io.Writer) {
	for _, key := range slices.Sorted(maps.Keys(r.failures)) {
		_, _ = fmt.Fprintf(output, "  %s: %d\n", key, r.failures[key])
	}
}

// Print summarizes completed throughput and successful request latency.
func (r *Result) Print(output io.Writer) {
	rate := float64(r.Successful) / r.Elapsed.Seconds()
	_, _ = fmt.Fprintf(output, "\nElapsed:            %s (including drain)\n", r.Elapsed.Round(time.Millisecond))
	_, _ = fmt.Fprintf(output, "Successful pings:   %d\n", r.Successful)
	_, _ = fmt.Fprintf(output, "Failed requests:    %d\n", r.Failed())
	r.PrintFailures(output)
	r.Client.Print(output, r.Elapsed)
	_, _ = fmt.Fprintf(output, "Successful pings/s: %.1f\n", rate)
	_, _ = fmt.Fprintf(output, "Pings/day equivalent: %.0f\n", rate*secondsPerDay)
	_, _ = fmt.Fprintf(
		output,
		"Latency p50/p95/p99: %s / %s / %s (successful requests; 1ms buckets)\n",
		r.percentile(50),
		r.percentile(95),
		r.percentile(99),
	)
}
