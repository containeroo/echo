package metrics

import (
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/prometheus/client_golang/prometheus"
)

// queueWaitBuckets groups queue wait times in seconds, from 100 µs to 5 s.
var queueWaitBuckets = []float64{
	0.0001, 0.0005, // 100 and 500 µs
	0.001, 0.002, 0.005, // 1–5 ms around the default batch delay
	0.01, 0.025, 0.05, 0.1, 0.5, // 10–500 ms
	1, 5, // seconds
}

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
	// fallbackReasons contains prebound counters for the fixed routing reasons.
	fallbackReasons [ingestion.FallbackReasonCount]prometheus.Counter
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
		wait: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "echo_ingestion_queue_wait_seconds",
			Help:    "Time admitted pings wait for batch processing.",
			Buckets: queueWaitBuckets,
		}),
		size: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "echo_ingestion_batch_size",
			Help:    "Number of requests collected per batch.",
			Buckets: prometheus.ExponentialBuckets(1, 2, 11),
		}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "echo_ingestion_batch_duration_seconds",
			Help:    "Time spent processing a collected batch including fallbacks.",
			Buckets: prometheus.DefBuckets,
		}),
		committed: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "echo_ingestion_batched_pings_total",
			Help: "Ordinary pings committed in shared batch transactions.",
		}),
		fallback: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "echo_ingestion_fallback_pings_total",
			Help: "Admitted pings routed to synchronous processing.",
		}),
		failures: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "echo_ingestion_failed_pings_total",
			Help: "Admitted pings that returned a processing error.",
		}),
		rejected: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "echo_ingestion_rejected_pings_total",
			Help: "Pings refused by the bounded queue.",
		}),
	}
	reasons := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "echo_ingestion_fallback_reasons_total",
		Help: "Admitted pings routed to synchronous processing by initial routing reason.",
	}, []string{"reason"})
	for reason := range ingestion.FallbackReasonCount {
		m.fallbackReasons[reason] = reasons.WithLabelValues(reason.String())
	}
	r.registry.MustRegister(m.wait, m.size, m.duration, m.committed, m.fallback, reasons, m.failures, m.rejected)
	return m
}

// ObserveQueueWait records time from admission until processing starts.
func (m *ingestionMetrics) ObserveQueueWait(wait time.Duration) { m.wait.Observe(wait.Seconds()) }

// ObserveBatch records a completed collection and its individual results.
func (m *ingestionMetrics) ObserveBatch(size int, result ingestion.Result, duration time.Duration) {
	m.size.Observe(float64(size))
	m.duration.Observe(duration.Seconds())
	m.committed.Add(float64(result.Committed))
	m.fallback.Add(float64(result.Fallback))
	if result.Fallback > 0 {
		for reason, count := range result.FallbackReasons {
			if count > 0 {
				m.fallbackReasons[reason].Add(float64(count))
			}
		}
	}
	failures := 0
	for _, err := range result.Errors {
		if err != nil {
			failures++
		}
	}
	m.failures.Add(float64(failures))
}

// Reject records a request that was not admitted to the queue.
func (m *ingestionMetrics) Reject() { m.rejected.Inc() }
