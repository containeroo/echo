package metrics

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// RegisterPool registers process-local pgxpool statistics without querying PostgreSQL.
func (r *Registry) RegisterPool(stats func() *pgxpool.Stat) {
	if !r.isEnabled() || stats == nil {
		return
	}
	r.registry.MustRegister(newPoolCollector(stats))
}

// poolCollector exports a single pool statistics snapshot per scrape.
type poolCollector struct {
	// stats returns the current pool statistics.
	stats func() *pgxpool.Stat
	// connections describes counts by pool connection state.
	connections *prometheus.Desc
	// maxConnections describes the configured pool limit.
	maxConnections *prometheus.Desc
	// acquires describes successful connection acquisitions.
	acquires *prometheus.Desc
	// acquireDuration describes cumulative successful acquisition time.
	acquireDuration *prometheus.Desc
	// emptyAcquires describes successful acquisitions that encountered an empty pool.
	emptyAcquires *prometheus.Desc
	// emptyAcquireWait describes cumulative waiting time for successful empty-pool acquisitions.
	emptyAcquireWait *prometheus.Desc
	// canceledAcquires describes canceled acquisition attempts.
	canceledAcquires *prometheus.Desc
}

// newPoolCollector constructs descriptors for the application pool.
func newPoolCollector(stats func() *pgxpool.Stat) *poolCollector {
	return &poolCollector{
		stats:            stats,
		connections:      prometheus.NewDesc("echo_db_pool_connections", "Application pool connections by state.", []string{"state"}, nil),
		maxConnections:   prometheus.NewDesc("echo_db_pool_max_connections", "Configured application pool capacity.", nil, nil),
		acquires:         prometheus.NewDesc("echo_db_pool_acquires_total", "Successful connection acquisitions.", nil, nil),
		acquireDuration:  prometheus.NewDesc("echo_db_pool_acquire_duration_seconds_total", "Cumulative successful connection acquisition duration in seconds.", nil, nil),
		emptyAcquires:    prometheus.NewDesc("echo_db_pool_empty_acquires_total", "Successful acquisitions that encountered an empty pool.", nil, nil),
		emptyAcquireWait: prometheus.NewDesc("echo_db_pool_empty_acquire_wait_seconds_total", "Cumulative waiting time for successful empty-pool acquisitions in seconds.", nil, nil),
		canceledAcquires: prometheus.NewDesc("echo_db_pool_canceled_acquires_total", "Canceled connection acquisition attempts.", nil, nil),
	}
}

// Describe declares all pool descriptors.
func (c *poolCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.connections
	ch <- c.maxConnections
	ch <- c.acquires
	ch <- c.acquireDuration
	ch <- c.emptyAcquires
	ch <- c.emptyAcquireWait
	ch <- c.canceledAcquires
}

// Collect publishes pool statistics using their native gauge and counter semantics.
func (c *poolCollector) Collect(ch chan<- prometheus.Metric) {
	s := c.stats()
	ch <- prometheus.MustNewConstMetric(c.connections, prometheus.GaugeValue, float64(s.AcquiredConns()), "acquired")
	ch <- prometheus.MustNewConstMetric(c.connections, prometheus.GaugeValue, float64(s.IdleConns()), "idle")
	ch <- prometheus.MustNewConstMetric(c.connections, prometheus.GaugeValue, float64(s.ConstructingConns()), "constructing")
	ch <- prometheus.MustNewConstMetric(c.maxConnections, prometheus.GaugeValue, float64(s.MaxConns()))
	ch <- prometheus.MustNewConstMetric(c.acquires, prometheus.CounterValue, float64(s.AcquireCount()))
	ch <- prometheus.MustNewConstMetric(c.acquireDuration, prometheus.CounterValue, s.AcquireDuration().Seconds())
	ch <- prometheus.MustNewConstMetric(c.emptyAcquires, prometheus.CounterValue, float64(s.EmptyAcquireCount()))
	ch <- prometheus.MustNewConstMetric(c.emptyAcquireWait, prometheus.CounterValue, s.EmptyAcquireWaitTime().Seconds())
	ch <- prometheus.MustNewConstMetric(c.canceledAcquires, prometheus.CounterValue, float64(s.CanceledAcquireCount()))
}
