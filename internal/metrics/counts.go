package metrics

import (
	"context"
	"errors"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// countsTimeout bounds the database query performed during each scrape.
const countsTimeout = 3 * time.Second

// errCountsUnavailable prevents disclosure of database errors through Prometheus.
var errCountsUnavailable = errors.New("database counts unavailable")

// countsCollector exports one consistent snapshot of persisted monitoring state.
type countsCollector struct {
	// counts retrieves signal, alerting, and queued delivery counts in one query.
	counts func(context.Context) (signals, alerting, pending int64, err error)
	// signals describes the total signal count.
	signals *prometheus.Desc
	// alerting describes the persisted alerting signal count.
	alerting *prometheus.Desc
	// pending describes the pending delivery count.
	pending *prometheus.Desc
}

// newCountsCollector constructs the database-backed gauge collector.
func newCountsCollector(counts func(context.Context) (signals, alerting, pending int64, err error)) *countsCollector {
	return &countsCollector{
		counts:   counts,
		signals:  prometheus.NewDesc("echo_signals", "Number of persisted signals.", nil, nil),
		alerting: prometheus.NewDesc("echo_alerting", "Number of signals in the persisted alerting state.", nil, nil),
		pending:  prometheus.NewDesc("echo_pending_deliveries", "Number of pending notification deliveries.", nil, nil),
	}
}

// Describe declares all database-backed metric descriptors.
func (c *countsCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.signals
	ch <- c.alerting
	ch <- c.pending
}

// Collect publishes the current database counts or reports a failed scrape.
func (c *countsCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), countsTimeout)
	defer cancel()

	signals, alerting, pending, err := c.counts(ctx)
	if err != nil {
		// Do not expose database connection details in the scrape response.
		ch <- prometheus.NewInvalidMetric(c.signals, errCountsUnavailable)
		return
	}

	ch <- prometheus.MustNewConstMetric(c.signals, prometheus.GaugeValue, float64(signals))
	ch <- prometheus.MustNewConstMetric(c.alerting, prometheus.GaugeValue, float64(alerting))
	ch <- prometheus.MustNewConstMetric(c.pending, prometheus.GaugeValue, float64(pending))
}
