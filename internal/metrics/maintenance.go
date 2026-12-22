package metrics

import (
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/prometheus/client_golang/prometheus"
)

// maintenanceMetrics measures cooperative housekeeping without resource identifiers.
type maintenanceMetrics struct {
	// cycles counts due passes by result.
	cycles *prometheus.CounterVec
	// cycleDuration measures pass wall time including yields.
	cycleDuration prometheus.Histogram
	// batches counts retention attempts by category and result.
	batches *prometheus.CounterVec
	// batchDuration measures selection, deletion and commit wall time.
	batchDuration *prometheus.HistogramVec
	// pending shows unfinished sweeps on each independent schedule.
	pending *prometheus.GaugeVec
	// deleted counts committed primary deletions by category.
	deleted *prometheus.CounterVec
}

// MaintenanceObserver registers housekeeping collectors on maintenance-role processes only.
func (r *Registry) MaintenanceObserver() maintenance.Observer {
	if !r.isEnabled() {
		return nil
	}
	m := &maintenanceMetrics{
		cycles:        prometheus.NewCounterVec(prometheus.CounterOpts{Name: "echo_maintenance_cycles_total", Help: "Completed due maintenance passes by outcome."}, []string{"outcome"}),
		cycleDuration: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "echo_maintenance_cycle_duration_seconds", Help: "Maintenance pass wall time including yields.", Buckets: []float64{.01, .1, .5, 1, 2, 5, 10, 15, 30}}),
		batches:       prometheus.NewCounterVec(prometheus.CounterOpts{Name: "echo_maintenance_batches_total", Help: "Retention batch attempts by category and outcome."}, []string{"category", "outcome"}),
		batchDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "echo_maintenance_batch_duration_seconds", Help: "Retention batch selection, deletion and commit wall time.", Buckets: prometheus.DefBuckets}, []string{"category"}),
		pending:       prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "echo_maintenance_pending_sweeps", Help: "Unfinished retention sweeps after the most recent maintenance pass."}, []string{"schedule"}),
		deleted:       prometheus.NewCounterVec(prometheus.CounterOpts{Name: "echo_maintenance_deleted_rows_total", Help: "Committed primary records removed by retention category."}, []string{"category"}),
	}
	for _, outcome := range maintenance.Outcomes() {
		m.cycles.WithLabelValues(string(outcome))
	}
	for _, category := range maintenance.Categories() {
		m.deleted.WithLabelValues(string(category))
		m.batchDuration.WithLabelValues(string(category))
		for _, outcome := range maintenance.Outcomes() {
			m.batches.WithLabelValues(string(category), string(outcome))
		}
	}
	m.ObserveBacklog(0, false)
	r.registry.MustRegister(m.pending, m.cycles, m.cycleDuration, m.batches, m.batchDuration, m.deleted)
	return m
}

// ObserveBatch records one retention transaction outcome and its committed rows.
func (m *maintenanceMetrics) ObserveBatch(category maintenance.Category, outcome maintenance.Outcome, count int64, duration time.Duration) {
	m.batches.WithLabelValues(string(category), string(outcome)).Inc()
	m.batchDuration.WithLabelValues(string(category)).Observe(duration.Seconds())
	if outcome == maintenance.Success && count > 0 {
		m.deleted.WithLabelValues(string(category)).Add(float64(count))
	}
}

// ObserveCycle records a completed maintenance pass.
func (m *maintenanceMetrics) ObserveCycle(outcome maintenance.Outcome, duration time.Duration) {
	m.cycles.WithLabelValues(string(outcome)).Inc()
	m.cycleDuration.Observe(duration.Seconds())
}

// ObserveBacklog publishes the persisted progress of both schedules.
func (m *maintenanceMetrics) ObserveBacklog(general int, pings bool) {
	m.pending.WithLabelValues("general").Set(float64(general))
	var unfinished float64
	if pings {
		unfinished = 1
	}
	m.pending.WithLabelValues("pings").Set(unfinished)
}
