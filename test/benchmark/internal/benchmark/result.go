package benchmark

import (
	"fmt"
	"io"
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

// result accumulates outcomes and successful request latency without retaining individual samples.
type result struct {
	// success counts complete HTTP 200 OK responses with Echo's acknowledgement body.
	success int64
	// failures counts unsuccessful responses by status or transport error.
	failures map[string]int64
	// histogram holds successful request latencies rounded up to milliseconds.
	histogram [latencyBuckets]int64
	// elapsed includes draining requests admitted before the phase deadline.
	elapsed time.Duration
}

// recordSuccess adds an acknowledged request to the latency histogram.
func (r *result) recordSuccess(elapsed time.Duration) {
	r.success++
	bucket := min(int((elapsed+latencyResolution-1)/latencyResolution), latencyBuckets-1)
	r.histogram[bucket]++
}

// merge combines the outcomes and latency histogram of one worker.
func (r *result) merge(partial *result) {
	r.success += partial.success
	for key, count := range partial.failures {
		r.failures[key] += count
	}
	for i, count := range partial.histogram {
		r.histogram[i] += count
	}
}

// failed returns the total number of unsuccessful requests.
func (r *result) failed() int64 {
	var total int64
	for _, count := range r.failures {
		total += count
	}
	return total
}

// percentileMillis returns the upper millisecond bucket for the nearest-rank percentile.
func (r *result) percentileMillis(percent int64) float64 {
	if r.success == 0 {
		return 0
	}

	rank := (r.success*percent + 99) / 100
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
func (r *result) percentile(percent int64) string {
	if r.success == 0 {
		return "n/a"
	}
	bucket := r.percentileMillis(percent)
	if bucket == float64(latencyBuckets-1) {
		return ">=10s"
	}
	return (time.Duration(bucket) * latencyResolution).String()
}

// printFailures reports error categories deterministically.
func (r *result) printFailures(output io.Writer) {
	keys := make([]string, 0, len(r.failures))
	for key := range r.failures {
		keys = append(keys, key)
	}

	slices.Sort(keys)

	for _, key := range keys {
		_, _ = fmt.Fprintf(output, "  %s: %d\n", key, r.failures[key])
	}
}

// print summarizes completed throughput and successful request latency.
func (r *result) print(output io.Writer) {
	rate := float64(r.success) / r.elapsed.Seconds()
	_, _ = fmt.Fprintf(output, "\nElapsed:            %s (including drain)\n", r.elapsed.Round(time.Millisecond))
	_, _ = fmt.Fprintf(output, "Successful pings:   %d\n", r.success)
	_, _ = fmt.Fprintf(output, "Failed requests:    %d\n", r.failed())
	r.printFailures(output)
	_, _ = fmt.Fprintf(output, "Successful pings/s: %.1f\n", rate)
	_, _ = fmt.Fprintf(output, "Pings/day equivalent: %.0f\n", rate*secondsPerDay)
	_, _ = fmt.Fprintf(output, "Latency p50/p95/p99: %s / %s / %s (successful requests; 1ms buckets)\n", r.percentile(50), r.percentile(95), r.percentile(99))
}
