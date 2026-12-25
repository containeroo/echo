package runner

import (
	"context"
	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/load"
	"github.com/containeroo/echo/test/benchmark/internal/outage"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
	"net/http"
)

// runMeasurement collects diagnostics around a single measured window and verifies committed reports.
func runMeasurement(
	ctx context.Context,
	client *http.Client,
	session load.Session,
	signals int,
	config benchconfig.Config,
	output *benchreport.Writer,
) (benchreport.Report, error) {
	before, err := takeSnapshot(ctx, client, config)
	if err != nil {
		return benchreport.Report{}, err
	}

	if err := requestExpiredHistoryPruning(ctx, config, signals, before.pings); err != nil {
		return benchreport.Report{}, err
	}

	outageSettings := outage.Settings{
		Signals:           config.Outage.Signals,
		ExpectedBatchSize: config.Outage.ExpectedBatchSize,
		Duration:          config.Workload.Duration,
		Container:         config.Database.Container,
	}

	measurement, err := measureWithDiagnostics(ctx, session, config, outageSettings, output)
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

	if config.Workload.Burst {
		if err := checkBurst(ctx, config, signals, &measurement.load, before, after, output); err != nil {
			return benchreport.Report{}, err
		}
	}
	report, err := verifiedReport(config, signals, &measurement.load, before, after)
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
