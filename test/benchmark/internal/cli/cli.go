// Package cli parses benchmark flags and environment variables.
package cli

import (
	"errors"
	"os"
	"slices"
	"strings"

	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/profiling"
	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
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
func Parse(args []string, version string) (config benchconfig.Config, err error) {
	tf := appkitconfig.NewFlagSet("echo-benchmark", "ECHO_BENCHMARK", version)
	tf.SectionOrder(sectionConnection, sectionWorkload, sectionDiagnostics)
	tf.NoPositional()

	var endpoints connectionFlags
	registerConnectionFlags(tf, &endpoints)
	registerWorkloadFlags(tf, &config)
	registerDiagnosticsFlags(tf, &config, &endpoints)
	registerProfilingFlags(tf, &config.Profiling)
	tf.Validate(func() error {
		var err error
		config.Replicas, err = endpoints.replicas()
		if err != nil {
			return err
		}
		config.Observers, err = endpoints.observers()
		if err != nil {
			return err
		}
		return config.Validate()
	})

	if err := tf.Parse(args); err != nil {
		return benchconfig.Config{}, err
	}
	return config, nil
}

// registerConnectionFlags binds the application and management endpoints.
func registerConnectionFlags(tf *tinyflags.FlagSet, endpoints *connectionFlags) {
	tf.StringVar(&endpoints.urls, "url", "", "Comma-separated Echo application URLs").
		Section(sectionConnection).
		Required().
		Placeholder("URL")

	tf.StringVar(&endpoints.metricsURLs, "metrics-url", "", "Matching comma-separated Echo metrics URLs").
		Section(sectionConnection).
		Required().
		Placeholder("URL")
}

// registerWorkloadFlags binds the signal population, concurrency and phase durations.
func registerWorkloadFlags(tf *tinyflags.FlagSet, config *benchconfig.Config) {
	tf.StringVar(&config.Workload.IDsFile, "ids", "", "File containing benchmark signal UUIDs").
		Section(sectionWorkload).
		Required()
	tf.IntVar(&config.Workload.Concurrency, "concurrency", benchconfig.DefaultConcurrency, "Concurrent HTTP requests").
		Section(sectionWorkload).
		Placeholder("N")
	tf.IntVar(&config.Outage.Signals, "outage-signals", 0, "Additional signals made overdue during measurement").
		Section(sectionWorkload).
		Placeholder("N")
	tf.DurationVar(&config.Workload.Duration, "duration", benchconfig.DefaultDuration, "Measurement duration").
		Section(sectionWorkload).
		Placeholder("DUR")
	tf.DurationVar(&config.Workload.Warmup, "warmup", benchconfig.DefaultWarmup, "Warmup duration").
		Section(sectionWorkload).
		Placeholder("DUR")
}

// registerDiagnosticsFlags binds optional Docker diagnostics and the JSON output destination.
func registerDiagnosticsFlags(tf *tinyflags.FlagSet, config *benchconfig.Config, endpoints *connectionFlags) {
	tf.IntVar(&config.Outage.ExpectedBatchSize, "expected-batch-size", 0, "Verify minimum scheduler processing calls for this batch size (zero disables)").
		Section(sectionDiagnostics).
		Placeholder("N")
	tf.DurationVar(&config.DiagnosticsInterval, "diagnostics-interval", 0, "Extended PostgreSQL sampling interval (zero disables)").
		Section(sectionDiagnostics).
		Placeholder("DUR")
	tf.StringVar(&config.OutputFile, "output", "", "Write verified JSON results to this file").
		Section(sectionDiagnostics)
	tf.StringVar(&endpoints.containers, "echo-container", "", "Matching comma-separated Echo container names").
		Section(sectionDiagnostics)
	tf.StringVar(&config.Database.Container, "postgres-container", "", "Disposable PostgreSQL container name").
		Section(sectionDiagnostics)
	tf.IntVar(&config.Database.Connections, "database-connections", 0, "Total database pool limit across replicas (metadata)").
		Section(sectionDiagnostics).
		Placeholder("N")
	defaults := ingestion.DefaultConfig()
	tf.IntVar(&config.Ingestion.Size, "ingestion-batch-size", defaults.Size, "Fixture maximum batch size (metadata)").
		Section(sectionDiagnostics).
		Placeholder("N")
	tf.DurationVar(&config.Ingestion.Delay, "ingestion-batch-delay", defaults.Delay, "Fixture batch delay (metadata)").
		Section(sectionDiagnostics).
		Placeholder("DUR")
	tf.IntVar(&config.Ingestion.Workers, "ingestion-workers", defaults.Workers, "Fixture ingestion workers (metadata)").
		Section(sectionDiagnostics).
		Placeholder("N")
	tf.IntVar(&config.Ingestion.QueueSize, "ingestion-queue-size", defaults.QueueSize, "Fixture ingestion queue capacity (metadata)").
		Section(sectionDiagnostics).
		Placeholder("N")
	tf.IntVar(&config.Database.HistoryPerSignal, "history-per-signal", 0, "Pre-seeded ordinary pings per signal (metadata)").
		Section(sectionWorkload).
		Placeholder("N")
	tf.IntVar(&config.Database.ExpiredHistoryPerSignal, "expired-history-per-signal", 0, "Pre-seeded expired pings per signal for age-retention experiments").
		Section(sectionWorkload).
		Placeholder("N")
	tf.StringVar(&config.Database.EventAgeIndex, "event-age-index", "", "Fixture global event timestamp index (btree or brin, metadata)").
		Section(sectionDiagnostics).
		Placeholder("AGE")
	tf.IntVar(&config.Database.PingHistoryLimit, "ping-history-limit", 0, "Fixture ping count limit (metadata; zero disables maintenance)").
		Section(sectionWorkload).
		Placeholder("N")
	tf.BoolVar(&config.Database.AnalyzeAfterWarmup, "analyze-after-warmup", false, "Analyze fixture tables after warmup").
		Section(sectionDiagnostics)
	tf.Float64Var(&config.Database.ExplainSampleRate, "explain-sample-rate", 0, "Server-side plan sampling fraction (metadata)").
		Section(sectionDiagnostics).
		Placeholder("N")
	tf.StringVar(&config.Database.Image, "postgres-image", "", "PostgreSQL image (metadata)").
		Section(sectionDiagnostics).
		Placeholder("IMAGE")
	tf.StringVar(&config.Revision, "revision", "", "Echo source revision (metadata)").
		Section(sectionDiagnostics)
	tf.StringVar(&config.Topology, "topology", "", "Deployment layout (metadata)").
		Section(sectionDiagnostics)
	tf.IntVar(&config.ProcessCount, "process-count", 0, "Total Echo processes (metadata)").
		Section(sectionDiagnostics).
		Placeholder("N")
	tf.StringVar(&config.CPUsPerProcess, "cpus-per-process", "", "Docker CPU limit per Echo process (metadata)").
		Section(sectionDiagnostics).
		Placeholder("CPU")
	tf.StringVar(&config.MemoryPerProcess, "memory-per-process", "", "Docker memory limit per Echo process (metadata)").
		Section(sectionDiagnostics).
		Placeholder("LIMIT")

	tf.StringVar(&endpoints.observerMetrics, "observer-metrics-url", "", "Comma-separated metrics URLs for non-ingestion processes").
		Section(sectionDiagnostics).
		Placeholder("URL")
	tf.StringVar(&endpoints.observerContainers, "observer-containers", "", "Matching Docker containers for non-ingestion processes").
		Section(sectionDiagnostics).
		Placeholder("CONTAINERS")
}

// connectionFlags holds the external comma-separated input until parsing finishes.
type connectionFlags struct {
	// urls lists application listeners.
	urls string
	// metricsURLs lists corresponding management endpoints.
	metricsURLs string
	// containers lists optional corresponding Docker container names.
	containers string
	// observerMetrics and observerContainers identify non-ingestion processes.
	observerMetrics, observerContainers string
}

// observers converts optional non-ingestion diagnostic endpoints into matched records.
func (f connectionFlags) observers() ([]benchconfig.Observer, error) {
	if f.observerMetrics == "" {
		if f.observerContainers != "" {
			return nil, errors.New("observer containers require matching metrics endpoints")
		}
		return nil, nil
	}
	metrics := strings.Split(f.observerMetrics, ",")
	containers := make([]string, len(metrics))
	if f.observerContainers != "" {
		containers = strings.Split(f.observerContainers, ",")
		if len(containers) != len(metrics) {
			return nil, errors.New("observer containers require matching metrics endpoints")
		}
	}
	observers := make([]benchconfig.Observer, len(metrics))
	for i := range metrics {
		observers[i] = benchconfig.Observer{MetricsURL: metrics[i], Container: containers[i]}
	}
	return observers, nil
}

// replicas converts positional CLI lists into matched replica configurations once.
func (f connectionFlags) replicas() ([]benchconfig.Replica, error) {
	urls := strings.Split(f.urls, ",")
	metrics := strings.Split(f.metricsURLs, ",")
	containers := make([]string, len(urls))
	if f.containers != "" {
		containers = strings.Split(f.containers, ",")
		if slices.Contains(containers, "") {
			return nil, errors.New("replica endpoints must be distinct and nonempty")
		}
	}
	if len(urls) != len(metrics) || len(urls) != len(containers) {
		return nil, errors.New("each replica requires matching application, metrics and optional Docker endpoints")
	}
	replicas := make([]benchconfig.Replica, len(urls))
	for i, url := range urls {
		replicas[i] = benchconfig.Replica{
			URL:        url,
			MetricsURL: metrics[i],
			Container:  containers[i],
		}
	}
	return replicas, nil
}

// registerProfilingFlags binds private fixture profiling settings without exposing the token as a flag.
func registerProfilingFlags(tf *tinyflags.FlagSet, config *benchconfig.Profiling) {
	tf.StringVar(&config.Mode, "profile-mode", "", "Optional runtime profile (cpu, allocs, heap, mutex, block, trace)").
		Section(sectionDiagnostics).
		Placeholder("MODE")
	tf.StringVar(&config.URL, "profile-url", "", "Private loopback profiling listener URL").
		Section(sectionDiagnostics).
		Placeholder("URL")
	tf.DurationVar(&config.Duration, "profile-duration", profiling.DefaultDuration, "Sampling duration or heap snapshot delay").
		Section(sectionDiagnostics).
		Placeholder("N")

	config.Token = os.Getenv("ECHO_BENCHMARK_PROFILE_TOKEN")
}
