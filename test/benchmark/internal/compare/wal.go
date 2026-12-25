package compare

import "github.com/containeroo/echo/test/benchmark/internal/metrics"

// compareWALTimings compares operation latencies only when timing and nonzero counts are available.
func (c *comparison) compareWALTimings(baseline, candidate map[string]float64) {
	for _, metric := range []metrics.Derived{metrics.WALWriteDuration, metrics.WALSyncDuration} {
		c.compareRatio(metric.Label, baseline, candidate, metric)
	}
}
