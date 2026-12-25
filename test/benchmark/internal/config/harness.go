package config

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/test/internal/profile/protocol"
)

const (
	// minConnectionsPerProcess is the minimum usable database pool per Echo process.
	minConnectionsPerProcess = 4
	// maxSeededHistoryRows bounds the disposable fixture size.
	maxSeededHistoryRows = 10_000_000
	// maxRoundComponent bounds suite progress counters.
	maxRoundComponent = 1_000_000
)

// errInvalidRound describes a malformed suite progress label.
var errInvalidRound = errors.New("invalid BENCH_ROUND: must have the form current/total (for example 1/6)")

// Harness contains the validated benchmark fixture environment, independent of Docker resources.
type Harness struct {
	// Burst schedules one ping per signal.
	Burst bool
	// Signals is the healthy signal population.
	Signals int
	// Concurrency is the simultaneous HTTP request count.
	Concurrency int
	// Duration is the measured request admission window.
	Duration time.Duration
	// Warmup is the unmeasured admission window.
	Warmup time.Duration
	// Location selects host or Docker-native load generation.
	Location ClientLocation
	// Outage counts additional waiting signals made overdue during the measurement.
	Outage int
	// ExpectedBatchSize specifies the scheduler batch size used for verification.
	ExpectedBatchSize int
	// SchedulerBatchSize is the scheduler transaction limit.
	SchedulerBatchSize int
	// Replicas counts Echo processes in the selected topology.
	Replicas int
	// Connections is the total database connection budget.
	Connections int
	// Layout selects combined or split runtime roles.
	Layout Layout
	// PostgresImage selects the fixture image.
	PostgresImage string
	// CPUs limits CPU allocation per Echo process.
	CPUs string
	// Memory limits memory allocation per Echo process.
	Memory string
	// PostgresCPUs sets cpu limit for postgresql.
	PostgresCPUs string
	// PostgresMemory sets memory limit for postgresql.
	PostgresMemory string
	// SharedBuffers sets postgresql shared buffers.
	SharedBuffers string
	// WALBuffers sets postgresql wal buffers.
	WALBuffers string
	// MaxConnections sets postgresql maximum connections.
	MaxConnections string
	// WALCompression selects optional PostgreSQL WAL compression.
	WALCompression WALCompression
	// MaxWAL overrides the PostgreSQL WAL budget when nonempty.
	MaxWAL string
	// Checkpoint overrides the PostgreSQL checkpoint timeout when nonempty.
	Checkpoint string
	// KeepDatabase retains only PostgreSQL after a verified measurement.
	KeepDatabase bool
	// History counts recent ordinary pings seeded per signal.
	History int
	// ScatterHistory interleaves expired and recent events in insertion order.
	ScatterHistory bool
	// ExpiredHistory counts expired ordinary pings seeded per signal.
	ExpiredHistory int
	// EventIndex selects the disposable event-age index.
	EventIndex EventIndex
	// PingLimit enables count-based retention when positive.
	PingLimit int
	// BatchSize bounds the number of pings per ingestion batch.
	BatchSize int
	// Workers counts ingestion workers per process.
	Workers int
	// QueueSize bounds the number of queued requests.
	QueueSize int
	// BatchDelay is the maximum collection window.
	BatchDelay time.Duration
	// Diagnostics enables PostgreSQL statistics sampling.
	Diagnostics bool
	// DiagnosticsInterval spaces diagnostic samples.
	DiagnosticsInterval time.Duration
	// Analyze refreshes planner statistics after warmup.
	Analyze bool
	// Explain enables sampled execution plans.
	Explain bool
	// ExplainRate is the plan sampling fraction.
	ExplainRate float64
	// Profile selects the private runtime profiling mode.
	Profile protocol.Mode
	// ProfileDuration is the requested capture duration.
	ProfileDuration time.Duration
	// Results contains the report directory.
	Results string
	// Output is the report filename within Results.
	Output string
	// Round labels suite progress.
	Round string
	// Summary selects compact console output.
	Summary bool
	// Report selects the console presentation.
	Report ReportMode
	// SQLWidth limits displayed SQL snippets.
	SQLWidth int
}

// Validate groups independent preflight checks to keep resource allocation fail-closed.
func (s *Harness) Validate() error {
	checks := []func() error{
		s.validateDeployment,
		s.validateWorkload,
		s.validateHistory,
		s.validateDiagnostics,
		s.validateOutput,
	}

	for _, validate := range checks {
		if err := validate(); err != nil {
			return err
		}
	}

	return nil
}

// validateDeployment checks the role topology and durability-preserving database options.
func (s Harness) validateDeployment() error {
	if s.Replicas < 1 {
		return errors.New("at least one Echo process is required")
	}

	if s.Layout == LayoutSplit && s.Replicas < 3 {
		return errors.New("split layout requires at least three Echo processes")
	}
	if !s.validConnectionBudget() {
		return errors.New("the total pool budget must divide evenly with at least four connections per replica")
	}

	return nil
}

// validateWorkload checks phase durations, location and ingestion bounds.
func (s Harness) validateWorkload() error {
	if s.Burst {
		if err := validateBurst(s.Warmup, s.Outage, s.PingLimit, s.History, s.ExpiredHistory); err != nil {
			return err
		}
	}

	if s.Duration <= 0 {
		return errors.New("invalid BENCH_DURATION: must be positive")
	}

	if s.Warmup < 0 {
		return errors.New("invalid BENCH_WARMUP: must be nonnegative")
	}

	if s.QueueSize < s.BatchSize {
		return errors.New("ingestion queue must accommodate one batch")
	}

	if s.BatchDelay < ingestion.MinBatchDelay || s.BatchDelay > ingestion.MaxBatchDelay {
		return errors.New("invalid BENCH_INGESTION_BATCH_DELAY: must be between 1us and 100ms")
	}

	if s.Outage > 0 && s.Duration <= OutageStartDelay {
		return errors.New("outage workload requires duration greater than 1s")
	}
	if s.ExpectedBatchSize > 0 && s.Outage == 0 {
		return errors.New("expected batch size requires an outage workload")
	}
	return nil
}

// validateHistory bounds the fixture size and isolates age pruning from count retention.
func (s Harness) validateHistory() error {
	if s.ScatterHistory && (s.History == 0 || s.ExpiredHistory == 0) {
		return errors.New("scattered history requires both recent and expired pings")
	}
	if s.ExpiredHistory > 0 && s.PingLimit > 0 {
		return errors.New("expired-history fixtures require BENCH_PING_HISTORY_LIMIT=0 to isolate age pruning")
	}
	if s.seededHistoryRows() > maxSeededHistoryRows {
		return errors.New("seeded ping history is limited to 10000000 rows")
	}
	return nil
}

// validateDiagnostics bounds plan sampling and runtime profile collection.
func (s Harness) validateDiagnostics() error {
	if s.Diagnostics && (s.DiagnosticsInterval < time.Second || s.DiagnosticsInterval > time.Minute) {
		return errors.New("invalid BENCH_DIAGNOSTICS_INTERVAL: must be between 1s and 1m")
	}
	if s.Explain && !(s.ExplainRate > 0 && s.ExplainRate <= 1) {
		return errors.New("invalid BENCH_EXPLAIN_SAMPLE_RATE: must be greater than zero and at most one")
	}
	if s.Profile == ProfileOff {
		return nil
	}

	if !s.Profile.Valid() || !s.Profile.ValidDuration(s.ProfileDuration) {
		return errors.New("invalid BENCH_PROFILE or BENCH_PROFILE_DURATION")
	}

	if s.ProfileDuration+protocol.StartDelay+protocol.EndMargin > s.Duration {
		return errors.New("measurement must be at least two seconds longer than profiling")
	}
	return nil
}

// validateOutput checks report filenames and optional suite progress.
func (s Harness) validateOutput() error {
	if !validOutputFilename(s.Output) {
		return errors.New("invalid BENCH_OUTPUT: must be a filename within BENCH_RESULTS_DIR")
	}
	if s.Round == "" {
		return nil
	}
	return validateRound(s.Round)
}

// validConnectionBudget reports whether each process receives an equal usable pool.
func (s Harness) validConnectionBudget() bool {
	return s.Replicas > 0 && s.Connections%s.Replicas == 0 && s.Connections/s.Replicas >= minConnectionsPerProcess
}

// seededHistoryRows counts recent and expired fixture rows.
func (s Harness) seededHistoryRows() int64 {
	return int64(s.Signals) * (int64(s.History) + int64(s.ExpiredHistory))
}

// validOutputFilename permits an optional filename but not a directory or traversal.
func validOutputFilename(name string) bool {
	return name == "" || (filepath.Base(name) == name && name != "." && name != "..")
}

// validateRound checks the optional suite progress label.
func validateRound(round string) error {
	current, total, ok := strings.Cut(round, "/")
	if !ok {
		return errInvalidRound
	}

	a, err := parseRoundComponent(current)
	if err != nil {
		return err
	}

	b, err := parseRoundComponent(total)
	if err != nil {
		return err
	}

	if a > b {
		return errors.New("invalid BENCH_ROUND: current must not exceed total")
	}
	return nil
}

// parseRoundComponent parses a positive, bounded suite counter.
func parseRoundComponent(value string) (int, error) {
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, errInvalidRound
	}
	if n < 1 || n > maxRoundComponent {
		return 0, errInvalidRound
	}
	return n, nil
}
