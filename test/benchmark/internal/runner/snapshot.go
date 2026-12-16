package runner

import (
	"context"
	"net/http"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	"github.com/containeroo/echo/test/benchmark/internal/postgres"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// measurementSnapshot stores diagnostics collected at a measurement boundary.
type measurementSnapshot struct {
	// metrics holds process-local counter values.
	metrics []map[string]float64
	// observers holds non-ingestion process counters in configured order.
	observers []map[string]float64
	// pings captures retained and pruned ordinary ping counts.
	pings benchreport.PingHistoryCounts
	// storage holds the absolute database allocation and WAL position when Docker is enabled.
	storage benchreport.StorageGrowth
	// postgres holds cumulative PostgreSQL statistics and relation sizes.
	postgres *postgres.Snapshot
}

// takeSnapshot reads counters and optional database allocation outside the admission window.
func takeSnapshot(ctx context.Context, client *http.Client, config benchconfig.Config) (measurementSnapshot, error) {
	var snapshot measurementSnapshot
	for _, replica := range config.Replicas {
		values, err := metrics.Scrape(ctx, client, replica.MetricsURL)
		if err != nil {
			return measurementSnapshot{}, err
		}

		snapshot.metrics = append(snapshot.metrics, values)
	}
	for _, observer := range config.Observers {
		values, err := metrics.Scrape(ctx, client, observer.MetricsURL)
		if err != nil {
			return measurementSnapshot{}, err
		}

		snapshot.observers = append(snapshot.observers, values)
	}
	if config.Database.Container != "" {
		var err error

		snapshot.pings, err = postgres.PingHistorySnapshot(ctx, config.Database.Container, config.Database.ExpiredHistoryPerSignal > 0)
		if err != nil {
			return measurementSnapshot{}, err
		}

		snapshot.storage, err = postgres.StorageSnapshot(ctx, config.Database.Container)
		if err != nil {
			return measurementSnapshot{}, err
		}

		snapshot.postgres, err = postgres.TakeSnapshot(ctx, config.Database.Container)
		if err != nil {
			return measurementSnapshot{}, err
		}
	}
	return snapshot, nil
}
