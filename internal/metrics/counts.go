package metrics

import (
	"context"
	"errors"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/prometheus/client_golang/prometheus"
)

// countsTimeout bounds the database query performed during each scrape.
const countsTimeout = 3 * time.Second

// errCountsUnavailable prevents disclosure of database errors through Prometheus.
var errCountsUnavailable = errors.New("database metrics unavailable")

// countsCollector exports one consistent snapshot of persisted monitoring state.
type countsCollector struct {
	// snapshot retrieves all database-backed metrics in one query.
	snapshot func(context.Context) (signal.OperationalSnapshot, error)
	// signals describes the total signal count.
	signals *prometheus.Desc
	// alerting describes the persisted alerting signal count.
	alerting *prometheus.Desc
	// pending describes the pending delivery count.
	pending *prometheus.Desc
	// inflight describes the count of unexpired leases.
	inflight *prometheus.Desc
	// expired describes the count of expired leases still in the queue.
	expired *prometheus.Desc
	// queueAge describes the oldest pending delivery age.
	queueAge *prometheus.Desc
	// schedulerLag describes the oldest overdue monitoring deadline.
	schedulerLag *prometheus.Desc
	// outcomes describes retained terminal delivery counts by status.
	outcomes *prometheus.Desc
}

// newCountsCollector constructs the database-backed gauge collector.
func newCountsCollector(snapshot func(context.Context) (signal.OperationalSnapshot, error)) *countsCollector {
	return &countsCollector{
		snapshot:     snapshot,
		signals:      prometheus.NewDesc("echo_signals", "Number of persisted signals.", nil, nil),
		alerting:     prometheus.NewDesc("echo_alerting", "Number of signals in the persisted alerting state.", nil, nil),
		pending:      prometheus.NewDesc("echo_pending_deliveries", "Number of pending notification deliveries.", nil, nil),
		inflight:     prometheus.NewDesc("echo_inflight_deliveries", "Number of pending deliveries with an unexpired lease.", nil, nil),
		expired:      prometheus.NewDesc("echo_expired_delivery_leases", "Number of pending deliveries with an expired lease.", nil, nil),
		queueAge:     prometheus.NewDesc("echo_delivery_queue_age_seconds", "Age of the oldest pending delivery since its original admission, or zero if empty.", nil, nil),
		schedulerLag: prometheus.NewDesc("echo_scheduler_lag_seconds", "Seconds since the earliest unprocessed monitoring deadline, or zero if none is overdue.", nil, nil),
		outcomes:     prometheus.NewDesc("echo_retained_delivery_outcomes", "Number of retained terminal deliveries by current status.", []string{"status"}, nil),
	}
}

// Describe declares all database-backed metric descriptors.
func (c *countsCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.signals
	ch <- c.alerting
	ch <- c.pending
	ch <- c.inflight
	ch <- c.expired
	ch <- c.queueAge
	ch <- c.schedulerLag
	ch <- c.outcomes
}

// Collect publishes the current database metrics or reports a failed scrape.
func (c *countsCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), countsTimeout)
	defer cancel()

	snapshot, err := c.snapshot(ctx)
	if err != nil {
		// Do not expose database connection details in the scrape response.
		ch <- prometheus.NewInvalidMetric(c.signals, errCountsUnavailable)
		return
	}

	ch <- prometheus.MustNewConstMetric(c.signals, prometheus.GaugeValue, float64(snapshot.Signals))
	ch <- prometheus.MustNewConstMetric(c.alerting, prometheus.GaugeValue, float64(snapshot.Alerting))
	ch <- prometheus.MustNewConstMetric(c.pending, prometheus.GaugeValue, float64(snapshot.Pending))
	ch <- prometheus.MustNewConstMetric(c.inflight, prometheus.GaugeValue, float64(snapshot.Inflight))
	ch <- prometheus.MustNewConstMetric(c.expired, prometheus.GaugeValue, float64(snapshot.ExpiredLeases))
	ch <- prometheus.MustNewConstMetric(c.queueAge, prometheus.GaugeValue, snapshot.QueueAgeSeconds)
	ch <- prometheus.MustNewConstMetric(c.schedulerLag, prometheus.GaugeValue, snapshot.SchedulerLagSeconds)
	ch <- prometheus.MustNewConstMetric(c.outcomes, prometheus.GaugeValue, float64(snapshot.Delivered), string(signal.DeliveryDelivered))
	ch <- prometheus.MustNewConstMetric(c.outcomes, prometheus.GaugeValue, float64(snapshot.Exhausted), string(signal.DeliveryExhausted))
	ch <- prometheus.MustNewConstMetric(c.outcomes, prometheus.GaugeValue, float64(snapshot.Cancelled), string(signal.DeliveryCancelled))
}
