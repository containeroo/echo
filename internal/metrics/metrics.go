// Package metrics provides optional Prometheus instrumentation for Echo.
package metrics

import (
	"context"
	"net/http"

	"github.com/containeroo/echo/internal/signal"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Registry owns Echo's private Prometheus registry and collectors.
// No collectors are allocated when collection is disabled.
type Registry struct {
	// enabled avoids metrics allocation and instrumentation when disabled.
	enabled bool
	// registry owns only explicitly registered collectors.
	registry *prometheus.Registry
	// database holds collectors that query shared storage.
	database *prometheus.Registry
	// httpRequests counts completed application requests.
	httpRequests *prometheus.CounterVec
	// httpDuration measures application request latency.
	httpDuration *prometheus.HistogramVec
	// reports contains prebound counters for each supported report kind.
	reports map[signal.ReportKind]prometheus.Counter
	// notificationAttempts counts completed notification sends.
	notificationAttempts *prometheus.CounterVec
	// notificationDuration measures notification send duration.
	notificationDuration *prometheus.HistogramVec
	// deliveryOutcomes counts committed queued attempt outcomes.
	deliveryOutcomes *prometheus.CounterVec
	// leaseRecoveries counts committed claims that replaced expired leases.
	leaseRecoveries prometheus.Counter
	// workerLeader indicates whether this replica owns the worker leadership session.
	workerLeader prometheus.Gauge
	// scheduler owns scheduler loop and database operation collectors.
	scheduler *schedulerMetrics
}

// NewRegistry constructs the private Prometheus registry when enabled.
func NewRegistry(enabled bool, version string, snapshot func(context.Context) (signal.OperationalSnapshot, error)) *Registry {
	if !enabled {
		return &Registry{}
	}

	r := &Registry{
		enabled:  true,
		registry: prometheus.NewRegistry(),
		database: prometheus.NewRegistry(),
		httpRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "echo_http_requests_total",
			Help: "Completed HTTP requests by method, matched route, and response code.",
		}, []string{"method", "route", "code"}),
		httpDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "echo_http_request_duration_seconds",
			Help:    "HTTP request duration by method and matched route.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
		notificationAttempts: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "echo_notification_attempts_total",
			Help: "Completed notification sender calls by receiver kind, source, and outcome.",
		}, []string{"kind", "source", "outcome"}),
		notificationDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "echo_notification_duration_seconds",
			Help:    "Notification sender duration by receiver kind and source.",
			Buckets: prometheus.DefBuckets,
		}, []string{"kind", "source"}),
		deliveryOutcomes: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "echo_delivery_outcomes_total",
			Help: "Committed queued delivery attempts by resulting status.",
		}, []string{"status"}),
		leaseRecoveries: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "echo_delivery_lease_recoveries_total",
			Help: "Committed claims that replaced an expired delivery lease.",
		}),
		workerLeader: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "echo_worker_leader",
			Help: "Whether this replica owns the active worker leadership session.",
		}),
	}

	r.scheduler = newSchedulerMetrics(r.registry)

	buildInfo := prometheus.NewGauge(prometheus.GaugeOpts{
		Name:        "echo_build_info",
		Help:        "Echo build metadata.",
		ConstLabels: prometheus.Labels{"version": version},
	})
	buildInfo.Set(1)

	reports := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "echo_signal_reports_total",
		Help: "Successfully committed signal reports, including repeated explicit failures.",
	}, []string{"kind"})

	r.reports = make(map[signal.ReportKind]prometheus.Counter, 5)

	for _, kind := range []signal.ReportKind{signal.ReportStart, signal.ReportHeartbeat, signal.ReportProgress, signal.ReportPing, signal.ReportFailure} {
		r.reports[kind] = reports.WithLabelValues(string(kind))
	}

	r.deliveryOutcomes.WithLabelValues(string(signal.DeliveryDelivered))
	r.deliveryOutcomes.WithLabelValues(string(signal.DeliveryRetrying))
	r.deliveryOutcomes.WithLabelValues(string(signal.DeliveryExhausted))

	r.registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		r.httpRequests, r.httpDuration, reports,
		r.notificationAttempts, r.notificationDuration, r.deliveryOutcomes, r.leaseRecoveries, r.workerLeader, buildInfo,
	)
	if snapshot != nil {
		r.database.MustRegister(newCountsCollector(snapshot))
	}

	return r
}

// isEnabled reports whether the registry is present and configured to collect metrics.
func (r *Registry) isEnabled() bool { return r != nil && r.enabled }

// Metrics returns the exposition handler, or a 404 handler when disabled.
func (r *Registry) Metrics() http.Handler {
	if !r.isEnabled() {
		return http.NotFoundHandler()
	}
	instance := promhttp.HandlerFor(r.registry, promhttp.HandlerOpts{})
	database := promhttp.HandlerFor(r.database, promhttp.HandlerOpts{})

	full := promhttp.HandlerFor(prometheus.Gatherers{r.registry, r.database}, promhttp.HandlerOpts{})
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Query().Get("scope") {
		case "instance":
			instance.ServeHTTP(w, req)
		case "database":
			database.ServeHTTP(w, req)
		case "":
			full.ServeHTTP(w, req)
		default:
			http.Error(w, "invalid metrics scope", http.StatusBadRequest)
		}
	})
}

// RecordReport counts a successfully committed signal report by its fixed kind.
func (r *Registry) RecordReport(kind signal.ReportKind) {
	if !r.isEnabled() {
		return
	}

	if counter, ok := r.reports[kind]; ok {
		counter.Inc()
	}
}
