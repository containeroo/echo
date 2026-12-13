package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/load"
	"github.com/containeroo/echo/test/benchmark/internal/outage"
	"github.com/containeroo/echo/test/benchmark/internal/postgres"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// RunBenchmark warms the shared connection pool, measures traffic, and verifies committed reports.
func RunBenchmark(ctx context.Context, config benchconfig.Config, output io.Writer) error {
	if err := config.Validate(); err != nil {
		return err
	}

	urls, err := load.Targets(config.ApplicationURLs(), config.Workload.IDsFile)
	if err != nil {
		return err
	}

	client := load.NewClient(config.Workload.Concurrency)
	defer client.CloseIdleConnections()

	_, _ = fmt.Fprintf(
		output,
		"Signals: %d | concurrency: %d | duration: %s | warmup: %s\n",
		len(urls[0]),
		config.Workload.Concurrency,
		config.Workload.Duration,
		config.Workload.Warmup,
	)
	if err := warmup(ctx, client, urls, config, output); err != nil {
		return err
	}

	if config.Database.AnalyzeAfterWarmup {
		_, _ = fmt.Fprintln(output, "Refreshing PostgreSQL statistics after warmup")
		if _, err := postgres.Query(ctx, config.Database.Container, "ANALYZE signals; ANALYZE signal_state; ANALYZE signal_events; ANALYZE signal_runs;"); err != nil {
			return err
		}
	}

	report, err := runMeasurement(ctx, client, urls, config, output)
	if err != nil {
		return err
	}
	report.PrintDiagnostics(output)
	if report.Profile != nil {
		_, _ = fmt.Fprintf(output, "Runtime profile: %s\n", filepath.Join(filepath.Dir(config.OutputFile), report.Profile.File))
	}
	if config.OutputFile != "" {
		if err := benchreport.Write(config.OutputFile, report); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(output, "JSON result: %s\n", config.OutputFile)
	}
	return nil
}

// runMeasurement collects diagnostics around a single measured window and verifies committed reports.
func runMeasurement(
	ctx context.Context,
	client *http.Client,
	urls [][]string,
	config benchconfig.Config,
	output io.Writer,
) (benchreport.Report, error) {
	before, err := takeSnapshot(ctx, client, config)
	if err != nil {
		return benchreport.Report{}, err
	}
	if err := requestExpiredHistoryPruning(ctx, config, len(urls[0]), before.pings); err != nil {
		return benchreport.Report{}, err
	}
	outageSettings := outage.Settings{
		Signals:           config.Outage.Signals,
		ExpectedBatchSize: config.Outage.ExpectedBatchSize,
		Duration:          config.Workload.Duration,
		Container:         config.Database.Container,
	}
	measurement, err := measureWithDiagnostics(ctx, client, urls, config, outageSettings, output)
	if err != nil {
		return benchreport.Report{}, err
	}
	if err := ctx.Err(); err != nil {
		return benchreport.Report{}, err
	}
	after, err := takeSnapshot(ctx, client, config)
	if err != nil {
		return benchreport.Report{}, err
	}
	report, err := verifiedReport(config, len(urls[0]), &measurement.load, before, after, output)
	if err != nil {
		return benchreport.Report{}, err
	}
	if measurement.outage != nil {
		if err := outage.Verify(ctx, outageSettings, report.Counters); err != nil {
			return benchreport.Report{}, err
		}
	}
	report.Outage = measurement.outage
	report.Resources = measurement.resources
	report.Extended = measurement.extended
	report.Profile = measurement.profile
	return report, nil
}

// warmup primes connections without including those requests in measured throughput.
func warmup(
	ctx context.Context,
	client *http.Client,
	urls [][]string,
	config benchconfig.Config,
	output io.Writer,
) error {
	if config.Workload.Warmup == 0 {
		return nil
	}
	warm := load.Measure(ctx, client, urls, config.Workload.Concurrency, config.Workload.Warmup, 1)
	_, _ = fmt.Fprintf(output, "Warmup: %d successful, %d failed\n", warm.Successful, warm.Failed())
	if warm.Failed() > 0 || warm.Successful == 0 {
		warm.PrintFailures(output)
		return errors.New("warmup failed")
	}
	return nil
}
