// Package cli parses benchmark flags and environment variables.
package cli

import (
	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/test/benchmark/internal/benchmark"
)

const (
	// sectionConnection groups the application and metrics endpoints.
	sectionConnection = "Connection"
	// sectionWorkload groups the load generator settings.
	sectionWorkload = "Workload"
	// sectionDiagnostics groups optional resource measurements and output.
	sectionDiagnostics = "Diagnostics"
)

// Parse registers and parses the benchmark configuration.
func Parse(args []string, version string) (config benchmark.Config, err error) {
	tf := appkitconfig.NewFlagSet("echo-benchmark", "ECHO_BENCHMARK", version)
	tf.SectionOrder(sectionConnection, sectionWorkload, sectionDiagnostics)
	tf.NoPositional()

	registerConnectionFlags(tf, &config)
	registerWorkloadFlags(tf, &config)
	registerDiagnosticsFlags(tf, &config)
	tf.Validate(config.Validate)

	if err := tf.Parse(args); err != nil {
		return benchmark.Config{}, err
	}
	return config, nil
}

// registerConnectionFlags binds the application and management endpoints.
func registerConnectionFlags(tf *tinyflags.FlagSet, config *benchmark.Config) {
	tf.StringVar(&config.URL, "url", "", "Echo application URL").
		Section(sectionConnection).
		Required()

	tf.StringVar(&config.MetricsURL, "metrics-url", "", "Echo metrics URL").
		Section(sectionConnection).
		Required()
}

// registerWorkloadFlags binds the signal population, concurrency and phase durations.
func registerWorkloadFlags(tf *tinyflags.FlagSet, config *benchmark.Config) {
	tf.StringVar(&config.IDsFile, "ids", "", "File containing benchmark signal UUIDs").
		Section(sectionWorkload).
		Required()

	tf.IntVar(&config.Concurrency, "concurrency", benchmark.DefaultConcurrency, "Concurrent HTTP requests").
		Section(sectionWorkload)

	tf.IntVar(&config.OutageSignals, "outage-signals", 0, "Additional signals made overdue during measurement").Section(sectionWorkload)

	tf.DurationVar(&config.Duration, "duration", benchmark.DefaultDuration, "Measurement duration").
		Section(sectionWorkload)

	tf.DurationVar(&config.Warmup, "warmup", benchmark.DefaultWarmup, "Warmup duration").
		Section(sectionWorkload)
}

// registerDiagnosticsFlags binds optional Docker diagnostics and the JSON output destination.
func registerDiagnosticsFlags(tf *tinyflags.FlagSet, config *benchmark.Config) {
	tf.IntVar(&config.ExpectedBatchSize, "expected-batch-size", 0, "Verify minimum scheduler processing calls for this batch size (zero disables)").Section(sectionDiagnostics)
	tf.StringVar(&config.OutputFile, "output", "", "Write verified JSON results to this file").Section(sectionDiagnostics)
	tf.StringVar(&config.EchoContainer, "echo-container", "", "Disposable Echo container name").Section(sectionDiagnostics)
	tf.StringVar(&config.PostgresContainer, "postgres-container", "", "Disposable PostgreSQL container name").Section(sectionDiagnostics)
	tf.IntVar(&config.DatabaseConnections, "database-connections", 0, "Configured database pool limit (metadata)").Section(sectionDiagnostics)
	tf.StringVar(&config.PostgresImage, "postgres-image", "", "PostgreSQL image (metadata)").Section(sectionDiagnostics)
	tf.StringVar(&config.Revision, "revision", "", "Echo source revision (metadata)").Section(sectionDiagnostics)
}
