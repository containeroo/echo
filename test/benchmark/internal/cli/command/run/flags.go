package run

import (
	"os"

	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/internal/ingestion"
	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/internal/profile/protocol"
)

// registerWorkloadFlags binds the signal targets, concurrency and phase durations.
func registerWorkloadFlags(tf *tinyflags.FlagSet, config *benchconfig.Workload) {
	tf.StringVar(&config.ClientNetwork, "client-network", "", "Docker network for native load generation (empty uses host)").
		Section(sectionWorkload)
	tf.StringVar(&config.ClientImage, "client-image", "", "Native load worker image").
		Section(sectionWorkload)
	tf.StringVar(&config.ClientContainer, "client-container", "", "Disposable native load worker container name").
		Section(sectionWorkload)
	tf.StringVar(&config.IDsFile, "ids", "", "File containing benchmark signal UUIDs").
		Section(sectionWorkload).
		Required()
	tf.IntVar(&config.Concurrency, "concurrency", benchconfig.DefaultConcurrency, "Concurrent HTTP requests").
		Section(sectionWorkload)
	tf.BoolVar(&config.Burst, "burst", false, "Schedule one ping per signal across the measurement window").Section(sectionWorkload)
	tf.DurationVar(&config.Duration, "duration", benchconfig.DefaultDuration, "Measurement duration").
		Section(sectionWorkload)
	tf.DurationVar(&config.Warmup, "warmup", benchconfig.DefaultWarmup, "Warmup duration").
		Section(sectionWorkload)
}

// registerSchedulerFlags binds the optional scheduler outage and verification settings.
func registerSchedulerFlags(tf *tinyflags.FlagSet, config *benchconfig.Outage) {
	tf.IntVar(&config.Signals, "outage-signals", 0, "Additional signals made overdue during measurement").
		Section(sectionScheduler)
	tf.IntVar(&config.SchedulerBatchSize, "scheduler-batch-size", 0, "Fixture scheduler transaction limit (metadata; zero unspecified)").
		Section(sectionScheduler)
	tf.IntVar(&config.ExpectedBatchSize, "expected-batch-size", 0, "Verify minimum scheduler processing calls for this batch size (zero disables)").
		Section(sectionScheduler)
}

// registerDatabaseFlags records the migrated fixture, retention policy and seeded history.
func registerDatabaseFlags(tf *tinyflags.FlagSet, config *benchconfig.Database) {
	tf.StringVar(&config.Container, "postgres-container", "", "Disposable PostgreSQL container name").
		Section(sectionDatabase)
	tf.StringVar(&config.Image, "postgres-image", "", "PostgreSQL image (metadata)").
		Section(sectionDatabase)
	tf.IntVar(&config.Connections, "database-connections", 0, "Total database pool limit across replicas (metadata)").
		Section(sectionDatabase)
	tf.IntVar(&config.HistoryPerSignal, "history-per-signal", 0, "Pre-seeded ordinary pings per signal (metadata)").
		Section(sectionDatabase)
	tf.IntVar(&config.ExpiredHistoryPerSignal, "expired-history-per-signal", 0, "Pre-seeded expired pings per signal for age-retention experiments").
		Section(sectionDatabase)
	tf.BoolVar(&config.ScatterHistory, "scatter-history", false, "Interleaved expired and recent pings (metadata)").
		Section(sectionDatabase)
	tf.StringVar(&config.EventAgeIndex, "event-age-index", "", "Fixture global event timestamp index (btree or brin, metadata)").
		Section(sectionDatabase)
	tf.IntVar(&config.PingHistoryLimit, "ping-history-limit", 0, "Fixture ping count limit (metadata; zero disables count retention)").
		Section(sectionDatabase)
}

// registerIngestionFlags records the same durable batch configuration as the application.
func registerIngestionFlags(tf *tinyflags.FlagSet, config *ingestion.Config) {
	defaults := ingestion.DefaultConfig()
	tf.IntVar(&config.Size, "ingestion-batch-size", defaults.Size, "Fixture maximum batch size (metadata)").
		Section(sectionIngestion)
	tf.DurationVar(&config.Delay, "ingestion-batch-delay", defaults.Delay, "Fixture batch delay (metadata)").
		Section(sectionIngestion)
	tf.IntVar(&config.Workers, "ingestion-workers", defaults.Workers, "Fixture ingestion workers (metadata)").
		Section(sectionIngestion)
	tf.IntVar(&config.QueueSize, "ingestion-queue-size", defaults.QueueSize, "Fixture ingestion queue capacity (metadata)").
		Section(sectionIngestion)
}

// registerDiagnosticsFlags binds PostgreSQL sampling and planner diagnostics.
func registerDiagnosticsFlags(tf *tinyflags.FlagSet, config *benchconfig.Config) {
	tf.DurationVar(&config.DiagnosticsInterval, "diagnostics-interval", 0, "Extended PostgreSQL sampling interval (zero disables)").
		Section(sectionDiagnostics)
	tf.BoolVar(&config.Database.AnalyzeAfterWarmup, "analyze-after-warmup", false, "Analyze fixture tables after warmup").
		Section(sectionDiagnostics)
	tf.Float64Var(&config.Database.ExplainSampleRate, "explain-sample-rate", 0, "Server-side plan sampling fraction (metadata)").
		Section(sectionDiagnostics)
}

// registerProfilingFlags binds private fixture profiling without exposing the token as a flag.
func registerProfilingFlags(tf *tinyflags.FlagSet, config *benchconfig.Profiling) {
	tf.StringVar(&config.Mode, "profile-mode", "", "Optional runtime profile (cpu, allocs, heap, mutex, block, trace)").
		Section(sectionProfiling)
	tf.StringVar(&config.URL, "profile-url", "", "Private loopback profiling listener URL").
		Section(sectionProfiling)
	tf.DurationVar(&config.Duration, "profile-duration", protocol.DefaultDuration, "Sampling duration or heap snapshot delay").
		Section(sectionProfiling)

	config.Token = os.Getenv("ECHO_BENCHMARK_PROFILE_TOKEN")
}

// registerDeploymentFlags records the deployment layout and application resource limits.
func registerDeploymentFlags(tf *tinyflags.FlagSet, config *benchconfig.Config) {
	tf.StringVar(&config.Topology, "topology", "", "Deployment layout (metadata)").
		Section(sectionDeployment)
	tf.IntVar(&config.ProcessCount, "process-count", 0, "Total Echo processes (metadata)").
		Section(sectionDeployment)
	tf.StringVar(&config.CPUsPerProcess, "cpus-per-process", "", "Docker CPU limit per Echo process (metadata)").
		Section(sectionDeployment)
	tf.StringVar(&config.MemoryPerProcess, "memory-per-process", "", "Docker memory limit per Echo process (metadata)").
		Section(sectionDeployment)
}

// registerOutputFlags records the source revision and verified report destination.
func registerOutputFlags(tf *tinyflags.FlagSet, config *benchconfig.Config) {
	tinyflags.EnumVar(tf, &config.Report, "report", benchconfig.ReportAuto, "Console report mode",
		benchconfig.ReportAuto,
		benchconfig.ReportCompact,
		benchconfig.ReportDetailed,
		benchconfig.ReportDebug,
	).Section("Output")
	tf.IntVar(&config.SQLWidth, "sql-width", benchconfig.DefaultSQLWidth, "Maximum SQL snippet characters").Section("Output").Validate(tinyflags.Between(1, benchconfig.MaxSQLWidth))
	tf.BoolVar(&config.Summary, "summary", false, "Print a compact result instead of detailed diagnostics (JSON unchanged)").
		Section(sectionOutput)
	tf.StringVar(&config.Revision, "revision", "", "Echo source revision (metadata)").
		Section(sectionOutput)
	tf.StringVar(&config.OutputFile, "output", "", "Write verified JSON results to this file").
		Section(sectionOutput)
}
