package harness

import (
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/internal/profile/protocol"

	"github.com/containeroo/tinyflags"
)

// registerSettings binds the shared workload and deployment flags for a fixture.
func registerSettings(tf *tinyflags.FlagSet, s *config.Harness, lookup func(string) string) {
	tf.EnvPrefix("BENCH")
	tf.SetGetEnvFn(lookup)
	tf.NoPositional()
	tf.SectionOrder(
		"Workload",
		"Deployment",
		"History",
		"Ingestion",
		"Diagnostics",
		"Output",
	)

	registerWorkloadFlags(tf, s)
	registerDeploymentFlags(tf, s)
	registerHistoryFlags(tf, s)
	registerIngestionFlags(tf, s)
	registerDiagnosticsFlags(tf, s)
	registerOutputFlags(tf, s)

	tf.Validate(s.Validate)
}

// registerWorkloadFlags binds workload configuration.
func registerWorkloadFlags(tf *tinyflags.FlagSet, s *config.Harness) {
	tf.IntVar(&s.Signals, "signals", 10000, "Healthy signal count").
		Section("Workload").
		Validate(tinyflags.Between(1, 1000000))
	tf.IntVar(&s.Concurrency, "concurrency", config.DefaultConcurrency, "Concurrent HTTP clients").
		Section("Workload").
		Validate(tinyflags.Between(1, config.MaxConcurrency))
	tf.BoolVar(&s.Burst, "burst", false, "Schedule one ping per signal across the measurement window").
		Section("Workload")
	tf.DurationVar(&s.Duration, "duration", config.DefaultDuration, "Measurement duration").
		Section("Workload")
	tf.DurationVar(&s.Warmup, "warmup", config.DefaultWarmup, "Warmup duration").
		Section("Workload")
	tinyflags.EnumVar(tf, &s.Location, "client-location", config.ClientHost, "Load generator location",
		config.ClientHost,
		config.ClientDocker,
	).
		Section("Workload")
	tf.IntVar(&s.Outage, "outage-signals", 0, "Additional overdue signals").
		Section("Workload").
		Validate(tinyflags.Between(0, 1000000))
	tf.IntVar(&s.ExpectedBatchSize, "expected-batch-size", 0, "Expected scheduler batch size").
		Section("Workload").
		Validate(tinyflags.Between(0, 1000000))
	tf.IntVar(&s.SchedulerBatchSize, "scheduler-batch-size", 256, "Scheduler transaction limit").
		Section("Workload").
		Validate(tinyflags.Between(1, 1024))
}

// registerDeploymentFlags binds deployment configuration.
func registerDeploymentFlags(tf *tinyflags.FlagSet, s *config.Harness) {
	tf.IntVar(&s.Replicas, "replicas", 1, "Echo process count").
		Section("Deployment").
		Validate(tinyflags.Between(1, 16))
	tf.IntVar(&s.Connections, "db-connections", 32, "Total database pool budget").
		Section("Deployment").
		Validate(tinyflags.Between(4, 90))
	tinyflags.EnumVar(tf, &s.Layout, "layout", config.LayoutCombined, "Deployment layout",
		config.LayoutCombined,
		config.LayoutSplit,
	).
		Section("Deployment")
	tf.StringVar(&s.PostgresImage, "postgres-image", "postgres:19", "PostgreSQL image").
		Section("Deployment")
	tf.StringVar(&s.CPUs, "cpus", "", "CPU limit per Echo process").
		Section("Deployment")
	tf.StringVar(&s.Memory, "memory", "", "Memory limit per Echo process").
		Section("Deployment")
	tf.StringVar(&s.PostgresCPUs, "postgres-cpus", "", "CPU limit for PostgreSQL").
		Section("Deployment")
	tf.StringVar(&s.PostgresMemory, "postgres-memory", "", "Memory limit for PostgreSQL").
		Section("Deployment")
	tf.StringVar(&s.SharedBuffers, "postgres-shared-buffers", "", "PostgreSQL shared buffers").
		Section("Deployment")
	tf.StringVar(&s.WALBuffers, "postgres-wal-buffers", "", "PostgreSQL WAL buffers").
		Section("Deployment")
	tf.StringVar(&s.MaxConnections, "postgres-max-connections", "", "PostgreSQL maximum connections").
		Section("Deployment")
	tinyflags.EnumVar(tf, &s.WALCompression, "wal-compression", config.WALCompressionDefault, "PostgreSQL WAL compression",
		config.WALCompressionDefault,
		config.WALCompressionOff,
		config.WALCompressionOn,
		config.WALCompressionPGLZ,
		config.WALCompressionLZ4,
		config.WALCompressionZstd,
	).
		Section("Deployment")
	tf.StringVar(&s.MaxWAL, "max-wal-size", "", "PostgreSQL maximum WAL size").
		Section("Deployment")
	tf.StringVar(&s.Checkpoint, "checkpoint-timeout", "", "PostgreSQL checkpoint timeout").
		Section("Deployment")
	tf.BoolVar(&s.KeepDatabase, "keep-database", false, "Retain database after a verified run").
		Section("Deployment")
}

// registerHistoryFlags binds history configuration.
func registerHistoryFlags(tf *tinyflags.FlagSet, s *config.Harness) {
	tf.IntVar(&s.History, "history-per-signal", 0, "Historical pings per signal").
		Section("History").
		Validate(tinyflags.Between(0, 1000))
	tf.IntVar(&s.ExpiredHistory, "expired-history-per-signal", 0, "Expired pings per signal").
		Section("History").
		Validate(tinyflags.Between(0, 1000))
	tf.BoolVar(&s.ScatterHistory, "scatter-history", false, "Interleave expired and recent pings").
		Section("History")
	tinyflags.EnumVar(tf, &s.EventIndex, "event-age-index", config.EventIndexBRIN, "Event timestamp index",
		config.EventIndexBTree,
		config.EventIndexBRIN,
	).
		Section("History")
	tf.IntVar(&s.PingLimit, "ping-history-limit", 0, "Ping history count limit").
		Section("History").
		Validate(tinyflags.Between(0, 1000000))
}

// registerIngestionFlags binds ingestion configuration.
func registerIngestionFlags(tf *tinyflags.FlagSet, s *config.Harness) {
	tf.IntVar(&s.BatchSize, "ingestion-batch-size", ingestion.DefaultBatchSize, "Ingestion batch size").
		Section("Ingestion").
		Validate(tinyflags.Between(0, ingestion.MaxBatchSize))
	tf.DurationVar(&s.BatchDelay, "ingestion-batch-delay", ingestion.DefaultBatchDelay, "Ingestion batch delay").
		Section("Ingestion")
	tf.IntVar(&s.Workers, "ingestion-workers", ingestion.DefaultWorkers, "Ingestion batch workers").
		Section("Ingestion").
		Validate(tinyflags.Between(1, ingestion.MaxWorkers))
	tf.IntVar(&s.QueueSize, "ingestion-queue-size", ingestion.DefaultQueueSize, "Ingestion queue capacity").
		Section("Ingestion").
		Validate(tinyflags.Between(1, ingestion.MaxQueueSize))
}

// registerDiagnosticsFlags binds diagnostics configuration.
func registerDiagnosticsFlags(tf *tinyflags.FlagSet, s *config.Harness) {
	tf.BoolVar(&s.Diagnostics, "diagnostics", false, "Collect PostgreSQL diagnostics").
		Section("Diagnostics")
	tf.DurationVar(&s.DiagnosticsInterval, "diagnostics-interval", time.Second, "Diagnostics sampling interval").
		Section("Diagnostics")
	tf.BoolVar(&s.Analyze, "analyze-after-warmup", false, "Analyze tables after warmup").
		Section("Diagnostics")
	tf.BoolVar(&s.Explain, "explain", false, "Collect sampled execution plans").
		Section("Diagnostics")
	tf.Float64Var(&s.ExplainRate, "explain-sample-rate", 0.001, "Execution plan sampling fraction").
		Section("Diagnostics")
	tinyflags.EnumVar(tf, &s.Profile, "profile", config.ProfileOff, "Runtime profile mode",
		config.ProfileOff,
		protocol.ModeCPU,
		protocol.ModeAllocs,
		protocol.ModeHeap,
		protocol.ModeMutex,
		protocol.ModeBlock,
		protocol.ModeTrace,
	).
		Section("Diagnostics")
	tf.DurationVar(&s.ProfileDuration, "profile-duration", 20*time.Second, "Profile capture duration").
		Section("Diagnostics")
}

// registerOutputFlags binds output configuration.
func registerOutputFlags(tf *tinyflags.FlagSet, s *config.Harness) {
	tf.StringVar(&s.Results, "results-dir", "test/benchmark/results", "Report directory").
		Section("Output")
	tf.StringVar(&s.Output, "output", "", "Report filename").
		Section("Output")
	tf.StringVar(&s.Round, "round", "", "Suite progress label").
		Section("Output")
	tinyflags.EnumVar(tf, &s.Report, "report", config.ReportAuto, "Console report mode",
		config.ReportAuto,
		config.ReportCompact,
		config.ReportDetailed,
		config.ReportDebug,
	).Section("Output")
	tf.IntVar(&s.SQLWidth, "sql-width", config.DefaultSQLWidth, "Maximum SQL snippet characters").
		Section("Output").
		Validate(tinyflags.Between(1, config.MaxSQLWidth))
	tf.BoolVar(&s.Summary, "summary", false, "Print compact results").
		Section("Output")
}
