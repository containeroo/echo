package benchmark

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// Run warms the shared connection pool, measures traffic, and verifies committed reports.
func Run(ctx context.Context, config Config, output io.Writer) error {
	if err := config.Validate(); err != nil {
		return err
	}

	urls, err := loadURLs(config.URL, config.IDsFile)
	if err != nil {
		return err
	}

	client := newClient(config.Concurrency)
	defer client.CloseIdleConnections()

	fmt.Fprintf(output, "Signals: %d | concurrency: %d | duration: %s | warmup: %s\n", len(urls), config.Concurrency, config.Duration, config.Warmup)
	if err := warmup(ctx, client, urls, config, output); err != nil {
		return err
	}

	report, err := runMeasurement(ctx, client, urls, config, output)
	if err != nil {
		return err
	}
	report.printDiagnostics(output)
	if config.OutputFile != "" {
		if err := writeReport(config.OutputFile, report); err != nil {
			return err
		}
		fmt.Fprintf(output, "JSON result: %s\n", config.OutputFile)
	}
	return nil
}

// measurementSnapshot stores diagnostics collected at a measurement boundary.
type measurementSnapshot struct {
	// metrics holds process-local counter values.
	metrics map[string]float64
	// storage holds the absolute database allocation and WAL position when Docker is enabled.
	storage StorageGrowth
	// postgres holds cumulative PostgreSQL statistics and relation sizes.
	postgres *postgresSnapshot
}

// takeSnapshot reads counters and optional database allocation outside the admission window.
func takeSnapshot(ctx context.Context, client *http.Client, config Config) (measurementSnapshot, error) {
	metrics, err := scrapeMetrics(ctx, client, config.MetricsURL)
	if err != nil {
		return measurementSnapshot{}, err
	}
	snapshot := measurementSnapshot{metrics: metrics}
	if config.PostgresContainer != "" {
		snapshot.storage, err = storageSnapshot(ctx, config.PostgresContainer)
		if err != nil {
			return measurementSnapshot{}, err
		}
		snapshot.postgres, err = takePostgresSnapshot(ctx, config.PostgresContainer)
		if err != nil {
			return measurementSnapshot{}, err
		}
	}
	return snapshot, nil
}

// runMeasurement collects diagnostics around a single measured window and verifies committed reports.
func runMeasurement(ctx context.Context, client *http.Client, urls []string, config Config, output io.Writer) (Report, error) {
	before, err := takeSnapshot(ctx, client, config)
	if err != nil {
		return Report{}, err
	}
	outage := startOutage(ctx, config, output)
	measured, resources, err := measureWithResources(ctx, client, urls, config)
	observation := <-outage
	if observation.err != nil {
		return Report{}, observation.err
	}
	measured.print(output)
	if err != nil {
		return Report{}, err
	}
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	after, err := takeSnapshot(ctx, client, config)
	if err != nil {
		return Report{}, err
	}
	report, err := verifiedReport(config, len(urls), &measured, before, after, output)
	if err != nil {
		return Report{}, err
	}
	if observation.result != nil {
		if err := verifyOutage(ctx, config, report.Counters); err != nil {
			return Report{}, err
		}
	}
	report.Outage = observation.result
	report.Resources = resources
	return report, nil
}

// verifiedReport rejects failed requests, counter resets and mismatched acknowledgements before publishing a result.
func verifiedReport(config Config, signals int, measured *result, before, after measurementSnapshot, output io.Writer) (Report, error) {
	committed := int64(after.metrics[reportMetric]) - int64(before.metrics[reportMetric])
	fmt.Fprintf(output, "Committed reports (metrics): %d\n", committed)
	if committed != measured.success {
		return Report{}, errors.New("committed report count differs from HTTP acknowledgements")
	}
	if measured.failed() > 0 || measured.success == 0 {
		return Report{}, errors.New("benchmark completed with failed requests or no successful pings")
	}
	counters, err := counterDeltas(before.metrics, after.metrics)
	if err != nil {
		return Report{}, err
	}
	report := newReport(config, signals, measured, committed, counters)
	if config.PostgresContainer != "" {
		if err := requireDiagnostics(counters); err != nil {
			return Report{}, err
		}
		storage, err := storageDifference(before.storage, after.storage)
		if err != nil {
			return Report{}, err
		}
		report.Storage = &storage
		report.Postgres, err = postgresDifference(before.postgres, after.postgres)
		if err != nil {
			return Report{}, err
		}
	}
	return report, nil
}

// resourceResult transfers completed diagnostics from the resource sampler.
type resourceResult struct {
	// samples holds aggregated container usage.
	samples map[string]ResourceUsage
	// err reports a failed diagnostic command.
	err error
}

// measureWithResources samples Docker separately from the HTTP load and stops it after the final drain.
func measureWithResources(ctx context.Context, client *http.Client, urls []string, config Config) (result, map[string]ResourceUsage, error) {
	sampleCtx, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan resourceResult, 1)
	go func() {
		samples, err := sampleResources(sampleCtx, config)
		done <- resourceResult{samples: samples, err: err}
	}()
	measured := measure(ctx, client, urls, config.Concurrency, config.Duration, 2)
	stop()
	resources := <-done
	return measured, resources.samples, resources.err
}

// warmup primes connections without including those requests in measured throughput.
func warmup(ctx context.Context, client *http.Client, urls []string, config Config, output io.Writer) error {
	if config.Warmup == 0 {
		return nil
	}
	warm := measure(ctx, client, urls, config.Concurrency, config.Warmup, 1)
	fmt.Fprintf(output, "Warmup: %d successful, %d failed\n", warm.success, warm.failed())
	if warm.failed() > 0 || warm.success == 0 {
		warm.printFailures(output)
		return errors.New("warmup failed")
	}
	return nil
}
