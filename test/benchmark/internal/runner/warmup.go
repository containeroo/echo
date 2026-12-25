package runner

import (
	"context"
	"errors"
	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/load"
	"github.com/containeroo/echo/test/benchmark/internal/postgres"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// analyzeFixtureSQL refreshes the statistics of the benchmark fixture tables.
const analyzeFixtureSQL = `
ANALYZE signals;
ANALYZE signal_state;
ANALYZE signal_events;
ANALYZE signal_pings;
ANALYZE signal_runs;
`

// refreshStatistics optionally analyzes the fixture after warmup and before measurement.
func refreshStatistics(ctx context.Context, database benchconfig.Database, output *benchreport.Writer) error {
	if !database.AnalyzeAfterWarmup {
		return nil
	}
	output.Println("Refreshing PostgreSQL statistics after warmup")
	_, err := postgres.Query(ctx, database.Container, analyzeFixtureSQL)
	return err
}

// warmup primes connections without including those requests in measured throughput.
func warmup(
	ctx context.Context,
	session load.Session,
	config benchconfig.Config,
	output *benchreport.Writer,
) error {
	if config.Workload.Warmup == 0 {
		return nil
	}

	warm, err := session.Measure(ctx, config.Workload.Warmup, 1, false)
	if err != nil {
		return err
	}

	output.Printf("Warmup: %d successful, %d failed\n", warm.Successful, warm.Failed())
	failed := warm.Failed() > 0 || warm.Successful == 0
	if config.DebugOutput() || failed {
		warm.Client.Print(output, warm.Elapsed)
	}
	if failed {
		warm.PrintFailures(output)
		return errors.New("warmup failed")
	}
	return nil
}
