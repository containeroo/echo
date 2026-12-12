package metrics

import (
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/prometheus/client_golang/prometheus"
)

// ingestionMetrics records bounded queue and batch outcomes without per-signal labels.
type ingestionMetrics struct {
	// wait measures the time admitted pings spend collecting or queued.
	wait prometheus.Histogram
	// size measures actual collected batch sizes.
	size prometheus.Histogram
	// duration measures database processing including synchronous fallbacks.
	duration prometheus.Histogram
	// committed counts ordinary pings committed through the shared transaction.
	committed prometheus.Counter
	// fallback counts pings routed through the synchronous path.
	fallback prometheus.Counter
	// failures counts admitted requests that did not complete successfully.
	failures prometheus.Counter
	// rejected counts requests refused before admission.
	rejected prometheus.Counter
}

// IngestionObserver registers the optional batcher collectors once during startup.
func (r *Registry) IngestionObserver() ingestion.Observer {
	if !r.isEnabled() {
		return nil
	}
	m := &ingestionMetrics{
		wait:      prometheus.NewHistogram(prometheus.HistogramOpts{Name: "echo_ingestion_queue_wait_seconds", Help: "Time admitted pings wait for batch processing.", Buckets: []float64{.0001, .0005, .001, .002, .005, .01, .025, .05, .1, .5, 1, 5}}),
		size:      prometheus.NewHistogram(prometheus.HistogramOpts{Name: "echo_ingestion_batch_size", Help: "Number of requests collected per batch.", Buckets: []float64{1, 2, 4, 8, 16, 32, 64, 128}}),
		duration:  prometheus.NewHistogram(prometheus.HistogramOpts{Name: "echo_ingestion_batch_duration_seconds", Help: "Time spent processing a collected batch including fallbacks.", Buckets: prometheus.DefBuckets}),
		committed: prometheus.NewCounter(prometheus.CounterOpts{Name: "echo_ingestion_batched_pings_total", Help: "Ordinary pings committed in shared batch transactions."}),
		fallback:  prometheus.NewCounter(prometheus.CounterOpts{Name: "echo_ingestion_fallback_pings_total", Help: "Admitted pings routed to synchronous processing."}),
		failures:  prometheus.NewCounter(prometheus.CounterOpts{Name: "echo_ingestion_failed_pings_total", Help: "Admitted pings that returned a processing error."}),
		rejected:  prometheus.NewCounter(prometheus.CounterOpts{Name: "echo_ingestion_rejected_pings_total", Help: "Pings refused by the bounded queue."}),
	}
	r.registry.MustRegister(m.wait, m.size, m.duration, m.committed, m.fallback, m.failures, m.rejected)
	return m
}

// ObserveQueueWait records time from admission until processing starts.
func (m *ingestionMetrics) ObserveQueueWait(wait time.Duration) { m.wait.Observe(wait.Seconds()) }

// ObserveBatch records a completed collection and its individual results.
func (m *ingestionMetrics) ObserveBatch(size, committed, fallback, failures int, duration time.Duration) {
	m.size.Observe(float64(size))
	m.duration.Observe(duration.Seconds())
	m.committed.Add(float64(committed))
	m.fallback.Add(float64(fallback))
	m.failures.Add(float64(failures))
}

// Reject records a request that was not admitted to the queue.
func (m *ingestionMetrics) Reject() { m.rejected.Inc() }
