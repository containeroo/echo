// Package cli parses benchmark flags and environment variables.
package cli

import (
	appkitconfig "github.com/containeroo/appkit/config"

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

// Parse registers and parses the benchmark configuration.
func Parse(args []string, version string) (config benchconfig.Config, err error) {
	tf := appkitconfig.NewFlagSet("echo-benchmark", "ECHO_BENCHMARK", version)
	tf.SectionOrder(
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
	tf.NoPositional()

	var endpoints connectionFlags
	registerConnectionFlags(tf, &endpoints)
	registerWorkloadFlags(tf, &config.Workload)
	registerSchedulerFlags(tf, &config.Outage)
	registerDatabaseFlags(tf, &config.Database)
	registerIngestionFlags(tf, &config.Ingestion)
	registerDiagnosticsFlags(tf, &config)
	registerProfilingFlags(tf, &config.Profiling)
	registerDeploymentFlags(tf, &config)
	registerOutputFlags(tf, &config)
	tf.Validate(func() error { return endpoints.apply(&config) })

	if err := tf.Parse(args); err != nil {
		return benchconfig.Config{}, err
	}
	return config, nil
}
