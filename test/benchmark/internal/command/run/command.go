// Package run registers the benchmark measurement command.
package run

import (
	"context"
	"io"

	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/test/benchmark/internal/benchmark"
	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
)

const (
	// sectionConnection groups application and management endpoints.
	sectionConnection = "Connection"
	// sectionWorkload groups load generation and timing.
	sectionWorkload = "Workload"
	// sectionScheduler groups outage verification.
	sectionScheduler = "Scheduler"
	// sectionDatabase groups database fixture settings.
	sectionDatabase = "Database"
	// sectionIngestion groups durable batch settings.
	sectionIngestion = "Ingestion"
	// sectionDiagnostics groups resource and SQL diagnostics.
	sectionDiagnostics = "Diagnostics"
	// sectionProfiling groups optional runtime captures.
	sectionProfiling = "Profiling"
	// sectionDeployment groups topology and resource budget metadata.
	sectionDeployment = "Deployment"
	// sectionOutput groups report identity and destination.
	sectionOutput = "Output"
)

// Register adds the measurement command and its flags to the command tree.
func Register(root *tinyflags.Command, stdout io.Writer) {
	command := root.Command("run", "Measure and verify committed Echo ping throughput")
	config := registerFlags(command)

	command.Run(func(ctx context.Context) error {
		return benchmark.Run(ctx, *config, stdout)
	})
}

// registerFlags binds measurement options and validates the completed configuration.
func registerFlags(command *tinyflags.Command) *benchconfig.Config {
	command.EnvPrefix("ECHO_BENCHMARK_")
	command.HideEnvs()
	command.Note("\nFlags can also be set using ECHO_BENCHMARK__<FLAG_NAME> environment variables.")
	command.SectionOrder(
		sectionConnection,
		sectionWorkload,
		sectionScheduler,
		sectionDatabase,
		sectionIngestion,
		sectionDiagnostics,
		sectionProfiling,
		sectionDeployment,
		sectionOutput,
	)
	command.NoPositional()

	config := &benchconfig.Config{}
	var endpoints connectionFlags
	tf := command.FlagSet
	registerConnectionFlags(tf, &endpoints)
	registerWorkloadFlags(tf, &config.Workload)
	registerSchedulerFlags(tf, &config.Outage)
	registerDatabaseFlags(tf, &config.Database)
	registerIngestionFlags(tf, &config.Ingestion)
	registerDiagnosticsFlags(tf, config)
	registerProfilingFlags(tf, &config.Profiling)
	registerDeploymentFlags(tf, config)
	registerOutputFlags(tf, config)
	command.Validate(func() error { return endpoints.apply(config) })

	return config
}
