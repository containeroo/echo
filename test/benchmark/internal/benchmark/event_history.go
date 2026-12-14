package benchmark

import (
	"context"
	"fmt"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/postgres"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// requestExpiredHistoryPruning admits a real housekeeping pass only after the baseline snapshot.
func requestExpiredHistoryPruning(ctx context.Context, config benchconfig.Config, signals int, before benchreport.PingHistoryCounts) error {
	if config.Database.ExpiredHistoryPerSignal == 0 {
		return nil
	}
	expected := int64(signals) * int64(config.Database.ExpiredHistoryPerSignal)
	if before.Expired == nil || *before.Expired != expected || before.Pruned != 0 {
		return fmt.Errorf("expired history fixture does not contain all %d seeded pings before measurement", expected)
	}

	// Match RequestMaintenance for this fixture, where count-based retention is disabled.
	// The normal maintenance worker consumes the request, preserving real locks and work limits.
	_, err := postgres.Query(ctx, config.Database.Container, `
UPDATE maintenance_status
SET requested = true,
    next_run = least(next_run, now()),
    state = CASE WHEN state = 'running' THEN state ELSE 'scheduled' END
WHERE singleton AND NOT requested
`)
	return err
}
