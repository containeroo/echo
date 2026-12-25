// Package runner orchestrates measurement and verifies committed results.
package runner

import (
	"context"
	"errors"
	"io"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/load"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// Run warms the shared connection pool, measures traffic, and verifies committed reports.
func Run(ctx context.Context, config benchconfig.Config, output io.Writer) error {
	writer := benchreport.NewWriter(output)
	err := run(ctx, config, writer)
	if writer.Err() == nil {
		return err
	}
	if err == nil {
		return writer.Err()
	}
	return errors.Join(err, writer.Err())
}

// run owns the load session and executes the benchmark phases in order.
func run(ctx context.Context, config benchconfig.Config, output *benchreport.Writer) error {
	if err := config.Validate(); err != nil {
		return err
	}
	urls, err := load.Targets(loadListeners(config), config.Workload.IDsFile)
	if err != nil {
		return err
	}

	client := load.NewClient(config.Workload.Concurrency)
	defer client.CloseIdleConnections()

	session, err := openLoadSession(ctx, config, urls)
	if err != nil {
		return err
	}
	defer session.Close() // nolint:errcheck

	signals := len(urls[0])
	output.Printf("Signals: %d | concurrency: %d | duration: %s | warmup: %s\n", signals, config.Workload.Concurrency, config.Workload.Duration, config.Workload.Warmup)

	if err := warmup(ctx, session, config, output); err != nil {
		return err
	}
	if err := refreshStatistics(ctx, config.Database, output); err != nil {
		return err
	}

	result, err := runMeasurement(ctx, client, session, signals, config, output)
	if err != nil {
		return err
	}

	return result.Publish(config, output)
}
