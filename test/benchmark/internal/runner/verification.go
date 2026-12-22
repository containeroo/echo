package runner

import (
	"errors"
	"fmt"
	"runtime"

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
	committed, counters, err := verifyReplicaCounters(
		before.metrics,
		after.metrics,
		measured.Replicas,
		config.Database.Container != "",
	)
	if err != nil {
		return benchreport.Report{}, err
	}

	if err := mergeObserverCounters(before.observers, after.observers, counters, config.Database.Container != ""); err != nil {
		return benchreport.Report{}, err
	}

	if config.Database.Container != "" && after.pings.Total()-before.pings.Total() != committed {
		return benchreport.Report{}, fmt.Errorf(
			"database recorded %d ping events for %d acknowledgements",
			after.pings.Total()-before.pings.Total(),
			committed,
		)
	}
	if measured.Failed() > 0 || measured.Successful == 0 {
		return benchreport.Report{}, errors.New("benchmark completed with failed requests or no successful pings")
	}
	if config.Ingestion.Size > 0 {
		if err := verifyBatchCounters(counters, committed); err != nil {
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

// verifyBatchCounters confirms the fixture actually used the batcher and accounted for every committed ping.
func verifyBatchCounters(counters map[string]float64, committed int64) error {
	batched, hasBatched := counters["echo_ingestion_batched_pings_total"]
	fallback, hasFallback := counters["echo_ingestion_fallback_pings_total"]
	if !hasBatched || !hasFallback || batched+fallback != float64(committed) {
		return errors.New("ingestion batch counters do not match committed pings")
	}
	if counters["echo_ingestion_batch_size_count"] <= 0 || counters["echo_ingestion_batch_size_sum"] != float64(committed) {
		return errors.New("ingestion batch collection counters do not match committed pings")
	}
	if counters["echo_ingestion_failed_pings_total"] != 0 || counters["echo_ingestion_rejected_pings_total"] != 0 {
		return errors.New("ingestion batch counters contain failed or rejected pings")
	}
	return metrics.VerifyFallbackReasons(counters)
}

// mergeObserverCounters adds non-ingestion diagnostics without treating them as acknowledged pings.
func mergeObserverCounters(before, after []map[string]float64, counters map[string]float64, diagnostics bool) error {
	for i, first := range before {
		last := after[i]
		if last[metrics.ReportCounter] != first[metrics.ReportCounter] {
			return fmt.Errorf("observer %d unexpectedly committed ping reports", i+1)
		}

		if err := mergeCounterDeltas(counters, first, last, diagnostics); err != nil {
			return err
		}
	}
	return nil
}

// verifyReplicaCounters checks each listener independently before combining diagnostic deltas.
func verifyReplicaCounters(
	before,
	after []map[string]float64,
	acknowledged []int64,
	diagnostics bool,
) (int64, map[string]float64, error) {
	var committed int64
	counters := make(map[string]float64)
	for i, first := range before {
		last := after[i]
		count := int64(last[metrics.ReportCounter]) - int64(first[metrics.ReportCounter])
		if count != acknowledged[i] || count <= 0 {
			return 0, nil, fmt.Errorf(
				"replica %d committed count %d differs from HTTP acknowledgements or received no traffic (%d)",
				i+1,
				count,
				acknowledged[i],
			)
		}

		if err := mergeCounterDeltas(counters, first, last, diagnostics); err != nil {
			return 0, nil, err
		}

		committed += count
	}
	return committed, counters, nil
}

// mergeCounterDeltas validates one process's counters before adding its diagnostic deltas.
func mergeCounterDeltas(counters, before, after map[string]float64, diagnostics bool) error {
	deltas, err := metrics.Deltas(before, after)
	if err != nil {
		return err
	}

	if diagnostics {
		if err := metrics.RequireDiagnostics(deltas); err != nil {
			return err
		}
	}

	for key, delta := range deltas {
		counters[key] += delta
	}
	return nil
}

// newReport constructs a result only after successful acknowledgements and commits have been verified.
func newReport(
	config benchconfig.Config,
	signals int,
	measured *load.Result,
	committed int64,
	counters map[string]float64,
) benchreport.Report {
	historyModel := "ring-16-age-only"
	if config.Database.PingHistoryLimit > 0 {
		historyModel = "ring-16"
	}
	report := benchreport.Report{
		SchemaVersion:           benchreport.SchemaVersion,
		Client:                  measured.Client,
		ReplicaAcknowledgements: measured.Replicas,
		Revision:                config.Revision,
		Topology:                config.Topology,
		ProcessCount:            config.ProcessCount,
		CPUsPerProcess:          config.CPUsPerProcess,
		MemoryPerProcess:        config.MemoryPerProcess,
		SchedulerBatchSize:      config.Outage.SchedulerBatchSize,
		Burst:                   measured.Burst,
		Workload: benchreport.Workload{
			Burst:                   config.Workload.Burst,
			Signals:                 signals,
			OutageSignals:           config.Outage.Signals,
			Concurrency:             config.Workload.Concurrency,
			Duration:                config.Workload.Duration,
			Warmup:                  config.Workload.Warmup,
			DatabaseConnections:     config.Database.Connections,
			HistoryPerSignal:        config.Database.HistoryPerSignal,
			ScatterHistory:          config.Database.ScatterHistory,
			ExpiredHistoryPerSignal: config.Database.ExpiredHistoryPerSignal,
			EventAgeIndex:           config.Database.EventAgeIndex,
			PingHistoryLimit:        config.Database.PingHistoryLimit,
			HistoryModel:            historyModel,
			AnalyzeAfterWarmup:      config.Database.AnalyzeAfterWarmup,
			ExplainSampleRate:       config.Database.ExplainSampleRate,
			PostgresImage:           config.Database.Image,
			Platform:                runtime.GOOS + "/" + runtime.GOARCH,
			ClientLocation:          "host",
		},
		ElapsedSeconds: measured.Elapsed.Seconds(),
		Successful:     measured.Successful,
		Failed:         measured.Failed(),
		Committed:      committed,
		PingsPerSecond: float64(measured.Successful) / measured.Elapsed.Seconds(),
		LatencyMillis: map[string]float64{
			"p50": measured.PercentileMillis(50),
			"p95": measured.PercentileMillis(95),
			"p99": measured.PercentileMillis(99),
		},
		Counters: counters,
	}
	if config.Workload.ClientNetwork != "" {
		report.Workload.ClientLocation = "docker"
	}
	if measured.Client != nil {
		report.Workload.Platform = measured.Client.Platform
	}
	if config.Ingestion.Size > 0 {
		report.Ingestion = &benchreport.IngestionSettings{
			Size:      config.Ingestion.Size,
			Delay:     config.Ingestion.Delay,
			Workers:   config.Ingestion.Workers,
			QueueSize: config.Ingestion.QueueSize,
		}
	}
	if measured.SuccessfulPerSecond != nil {
		started := measured.StartedAt.UTC()
		report.MeasurementStartedAt = &started
		report.SuccessfulPerSecond = measured.SuccessfulPerSecond
	}
	return report
}
