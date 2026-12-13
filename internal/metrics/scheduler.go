package metrics

import (
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/prometheus/client_golang/prometheus"
)

// schedulerMetrics owns process-local scheduler instrumentation.
type schedulerMetrics struct {
	// cycles counts completed cycles by outcome.
	cycles *prometheus.CounterVec
	// duration measures the full cycle, excluding sleep.
	duration prometheus.Histogram
	// wakes counts consumed wakeups by reason.
	wakes *prometheus.CounterVec
	// processing measures the deadline processing transaction.
	processing prometheus.Histogram
	// deadline measures the next-deadline query.
	deadline prometheus.Histogram
	// processed counts signals processed in committed transactions.
	processed prometheus.Counter
}

// newSchedulerMetrics registers bounded scheduler counters and latency histograms.
func newSchedulerMetrics(registry *prometheus.Registry) *schedulerMetrics {
	m := &schedulerMetrics{
		cycles:     prometheus.NewCounterVec(prometheus.CounterOpts{Name: "echo_scheduler_cycles_total", Help: "Completed scheduler cycles by outcome."}, []string{"outcome"}),
		duration:   prometheus.NewHistogram(prometheus.HistogramOpts{Name: "echo_scheduler_cycle_duration_seconds", Help: "Scheduler cycle duration excluding sleep."}),
		wakes:      prometheus.NewCounterVec(prometheus.CounterOpts{Name: "echo_scheduler_wakeups_total", Help: "Consumed scheduler wakeups by reason."}, []string{"reason"}),
		processing: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "echo_scheduler_process_duration_seconds", Help: "Deadline processing transaction duration."}),
		deadline:   prometheus.NewHistogram(prometheus.HistogramOpts{Name: "echo_scheduler_deadline_query_duration_seconds", Help: "Next deadline query duration."}),
		processed:  prometheus.NewCounter(prometheus.CounterOpts{Name: "echo_scheduler_processed_signals_total", Help: "Signals processed by committed scheduler transactions, including early schedule checks, pause and runtime deadlines."}),
	}
	for _, outcome := range []string{"success", "error"} {
		m.cycles.WithLabelValues(outcome)
	}
	for _, reason := range []signal.SchedulerWake{signal.WakeNotification, signal.WakeDeadline, signal.WakeRetry, signal.WakeFallback} {
		m.wakes.WithLabelValues(string(reason))
	}
	registry.MustRegister(m.cycles, m.duration, m.wakes, m.processing, m.deadline, m.processed)
	return m
}

// SchedulerObserver returns nil when scheduler instrumentation is disabled.
func (r *Registry) SchedulerObserver() signal.SchedulerObserver {
	if !r.isEnabled() {
		return nil
	}
	return r
}

// RecordSchedulerCycle observes a completed scheduler cycle.
func (r *Registry) RecordSchedulerCycle(duration time.Duration, err error) {
	if !r.isEnabled() {
		return
	}
	outcome := "success"
	if err != nil {
		outcome = "error"
	}
	r.scheduler.cycles.WithLabelValues(outcome).Inc()
	r.scheduler.duration.Observe(duration.Seconds())
}

// RecordSchedulerWake counts a consumed scheduler wakeup with a bounded label.
func (r *Registry) RecordSchedulerWake(reason signal.SchedulerWake) {
	if !r.isEnabled() {
		return
	}
	switch reason {
	case signal.WakeNotification, signal.WakeDeadline, signal.WakeRetry, signal.WakeFallback:
		r.scheduler.wakes.WithLabelValues(string(reason)).Inc()
	}
}
