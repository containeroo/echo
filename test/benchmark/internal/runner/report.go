package runner

import (
	"runtime"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/load"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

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
