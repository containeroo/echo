package runner

import (
	"errors"
	"fmt"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/load"
	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	"github.com/containeroo/echo/test/benchmark/internal/postgres"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// verifiedReport rejects failed requests, counter resets and mismatched acknowledgements before publishing a result.
func verifiedReport(
	config benchconfig.Config,
	signals int,
	measured *load.Result,
	before,
	after measurementSnapshot,
) (benchreport.Report, error) {
	committed, counters, err := metrics.VerifyReplicaCounters(
		before.metrics,
		after.metrics,
		measured.Replicas,
		config.Database.Container != "",
	)
	if err != nil {
		return benchreport.Report{}, err
	}

	if err := metrics.MergeObserverCounters(before.observers, after.observers, counters, config.Database.Container != ""); err != nil {
		return benchreport.Report{}, err
	}

	if config.Database.Container != "" && after.pings.Total()-before.pings.Total() != committed {
		return benchreport.Report{}, fmt.Errorf(
			"database recorded %d ping events for %d acknowledgements",
			after.pings.Total()-before.pings.Total(),
			committed,
		)
	}
	if err := verifyAcknowledgements(measured, committed); err != nil {
		return benchreport.Report{}, err
	}

	if config.Ingestion.Size > 0 {
		if err := metrics.VerifyBatchCounters(counters, committed); err != nil {
			return benchreport.Report{}, err
		}
	}
	report := newReport(config, signals, measured, committed, counters)
	if config.Database.Container != "" {
		storage, err := postgres.StorageDifference(before.storage, after.storage)
		if err != nil {
			return benchreport.Report{}, err
		}

		report.Storage = &storage
		report.PingHistory = &benchreport.PingHistoryChange{Before: before.pings, After: after.pings}

		report.Postgres, err = postgres.Difference(before.postgres, after.postgres)
		if err != nil {
			return benchreport.Report{}, err
		}
	}
	if !report.ExpiredHistoryMatchesPruned() {
		return benchreport.Report{}, errors.New("expired history pruning does not match retained expired pings")
	}
	return report, nil
}

// verifyAcknowledgements reconciles the load generator total with durable replica counts.
func verifyAcknowledgements(measured *load.Result, committed int64) error {
	if measured.Failed() > 0 || measured.Successful == 0 {
		return errors.New("benchmark completed with failed requests or no successful pings")
	}
	if measured.Successful != committed {
		return fmt.Errorf("load generator acknowledged %d pings but replicas committed %d", measured.Successful, committed)
	}

	return nil
}
