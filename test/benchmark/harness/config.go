package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/containeroo/echo/test/profile/protocol"
)

// settings contains the validated benchmark fixture environment, independent of Docker resources.
type settings struct {
	// signals is the healthy signal population.
	signals int
	// concurrency is the simultaneous HTTP request count.
	concurrency int
	// duration and warmup preserve the configured phase durations.
	duration, warmup string
	// location selects host or Docker-native load generation.
	location string
	// outage and expectedBatchSize configure scheduler verification.
	outage, expectedBatchSize int
	// schedulerBatchSize is the scheduler transaction limit.
	schedulerBatchSize int
	// replicas and connections define the process and total pool budgets.
	replicas, connections int
	// layout selects combined or split runtime roles.
	layout string
	// postgresImage selects the fixture image.
	postgresImage string
	// cpus and memory limit each Echo process.
	cpus, memory string
	// walCompression, maxWAL and checkpoint configure optional database tuning.
	walCompression, maxWAL, checkpoint string
	// keepDatabase retains only PostgreSQL after a verified measurement.
	keepDatabase bool
	// history and expiredHistory specify ordinary pings per signal.
	history, expiredHistory int
	// eventIndex selects the disposable event-age index.
	eventIndex string
	// pingLimit enables count-based retention when positive.
	pingLimit int
	// batchSize, workers and queueSize configure ingestion.
	batchSize, workers, queueSize int
	// batchDelay is the maximum collection window.
	batchDelay string
	// diagnostics enables PostgreSQL statistics sampling.
	diagnostics bool
	// diagnosticsInterval spaces diagnostic samples.
	diagnosticsInterval string
	// analyze refreshes planner statistics after warmup.
	analyze bool
	// explain enables sampled execution plans.
	explain bool
	// explainRate is the plan sampling fraction.
	explainRate string
	// profile and profileDuration configure private runtime profiling.
	profile, profileDuration string
	// results and output identify the report destination.
	results, output string
	// round labels suite progress.
	round string
	// summary selects compact console output.
	summary bool
}

// environment reads BENCH_* overrides while retaining the first preflight error.
type environment struct {
	// lookup allows isolated tests without mutating the process environment.
	lookup func(string) string
	// err records the first malformed value.
	err error
}

// value applies the same empty-value defaults as the Make presets.
func (e *environment) value(name, fallback string) string {
	if value := e.lookup("BENCH_" + name); value != "" {
		return value
	}
	return fallback
}

// invalid retains the first validation error.
func (e *environment) invalid(message string) {
	if e.err == nil {
		e.err = errors.New(message)
	}
}

// integer validates a bounded decimal integer before Docker is invoked.
func (e *environment) integer(name string, fallback, min, max int) int {
	value := e.value(name, strconv.Itoa(fallback))

	n, err := strconv.Atoi(value)
	if err != nil || strings.HasPrefix(value, "+") || n < min || n > max {
		e.invalid(fmt.Sprintf("invalid BENCH_%s: must be between %d and %d", name, min, max))
	}

	return n
}

// boolean accepts only the documented true/false spellings.
func (e *environment) boolean(name string) bool {
	value := e.value(name, "false")
	if value != "true" && value != "false" {
		e.invalid("invalid BENCH_" + name + ": must be true or false")
	}
	return value == "true"
}

// readSettings decodes the environment and rejects incompatible fixture options.
func readSettings(lookup func(string) string) (settings, error) {
	e := environment{lookup: lookup}
	s := settings{
		signals:            e.integer("SIGNALS", 10000, 1, 1000000),
		concurrency:        e.integer("CONCURRENCY", 64, 1, 4096),
		duration:           e.value("DURATION", "30s"),
		warmup:             e.value("WARMUP", "5s"),
		location:           e.value("CLIENT_LOCATION", "host"),
		outage:             e.integer("OUTAGE_SIGNALS", 0, 0, 1000000),
		expectedBatchSize:  e.integer("EXPECTED_BATCH_SIZE", 0, 0, 1000000),
		schedulerBatchSize: e.integer("SCHEDULER_BATCH_SIZE", 256, 1, 1024),

		replicas:       e.integer("REPLICAS", 1, 1, 16),
		connections:    e.integer("DB_CONNECTIONS", 32, 4, 90),
		layout:         e.value("LAYOUT", "combined"),
		postgresImage:  e.value("POSTGRES_IMAGE", "postgres:19"),
		cpus:           e.value("CPUS", ""),
		memory:         e.value("MEMORY", ""),
		walCompression: e.value("WAL_COMPRESSION", ""),
		maxWAL:         e.value("MAX_WAL_SIZE", ""),
		checkpoint:     e.value("CHECKPOINT_TIMEOUT", ""),
		keepDatabase:   e.boolean("KEEP_DATABASE"),

		history:        e.integer("HISTORY_PER_SIGNAL", 0, 0, 1000),
		expiredHistory: e.integer("EXPIRED_HISTORY_PER_SIGNAL", 0, 0, 1000),
		eventIndex:     e.value("EVENT_AGE_INDEX", "btree"),
		pingLimit:      e.integer("PING_HISTORY_LIMIT", 0, 0, 1000000),

		batchSize:  e.integer("INGESTION_BATCH_SIZE", 64, 0, 128),
		batchDelay: e.value("INGESTION_BATCH_DELAY", "2ms"),
		workers:    e.integer("INGESTION_WORKERS", 2, 1, 32),
		queueSize:  e.integer("INGESTION_QUEUE_SIZE", 4096, 1, 65536),

		diagnostics:         e.boolean("DIAGNOSTICS"),
		diagnosticsInterval: e.value("DIAGNOSTICS_INTERVAL", "1s"),
		analyze:             e.boolean("ANALYZE_AFTER_WARMUP"),
		explain:             e.boolean("EXPLAIN"),
		explainRate:         e.value("EXPLAIN_SAMPLE_RATE", "0.001"),
		profile:             e.value("PROFILE", "off"),
		profileDuration:     e.value("PROFILE_DURATION", "20s"),

		results: e.value("RESULTS_DIR", "test/benchmark/results"),
		output:  e.value("OUTPUT", ""),
		round:   e.value("ROUND", ""),
		summary: e.boolean("SUMMARY"),
	}

	if e.err != nil {
		return s, e.err
	}

	return s, s.validate()
}

// validate groups independent preflight checks to keep resource allocation fail-closed.
func (s settings) validate() error {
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
func (s settings) validateDeployment() error {
	if s.layout != "combined" && s.layout != "split" {
		return errors.New("invalid BENCH_LAYOUT: must be combined or split")
	}
	if s.layout == "split" && s.replicas < 3 {
		return errors.New("split layout requires at least three Echo processes")
	}
	if s.connections%s.replicas != 0 || s.connections/s.replicas < 4 {
		return errors.New("the total pool budget must divide evenly with at least four connections per replica")
	}
	switch s.walCompression {
	case "", "off", "on", "pglz", "lz4", "zstd":
		return nil
	}
	return errors.New("invalid BENCH_WAL_COMPRESSION")
}

// validateWorkload checks phase durations, location and ingestion bounds.
func (s settings) validateWorkload() error {
	if s.location != "host" && s.location != "docker" {
		return errors.New("invalid BENCH_CLIENT_LOCATION: must be host or docker")
	}

	duration, err := time.ParseDuration(s.duration)
	if err != nil || duration <= 0 {
		return errors.New("invalid BENCH_DURATION: must be positive")
	}

	warmup, err := time.ParseDuration(s.warmup)
	if err != nil || warmup < 0 {
		return errors.New("invalid BENCH_WARMUP: must be nonnegative")
	}

	if s.queueSize < s.batchSize {
		return errors.New("ingestion queue must accommodate one batch")
	}

	delay, err := time.ParseDuration(s.batchDelay)
	if err != nil || delay < time.Microsecond || delay > 100*time.Millisecond {
		return errors.New("invalid BENCH_INGESTION_BATCH_DELAY: must be between 1us and 100ms")
	}

	if s.outage > 0 && duration <= time.Second {
		return errors.New("outage workload requires duration greater than 1s")
	}
	if s.expectedBatchSize > 0 && s.outage == 0 {
		return errors.New("expected batch size requires an outage workload")
	}
	return nil
}

// validateHistory bounds the fixture size and isolates age pruning from count retention.
func (s settings) validateHistory() error {
	if s.eventIndex != "btree" && s.eventIndex != "brin" {
		return errors.New("invalid BENCH_EVENT_AGE_INDEX: must be btree or brin")
	}
	if s.expiredHistory > 0 && s.pingLimit > 0 {
		return errors.New("expired-history fixtures require BENCH_PING_HISTORY_LIMIT=0 to isolate age pruning")
	}
	if int64(s.signals)*int64(s.history+s.expiredHistory) > 10000000 {
		return errors.New("seeded ping history is limited to 10000000 rows")
	}
	return nil
}

// validateDiagnostics bounds plan sampling and runtime profile collection.
func (s settings) validateDiagnostics() error {
	if s.diagnostics {
		interval, err := time.ParseDuration(s.diagnosticsInterval)
		if err != nil || interval < time.Second || interval > time.Minute {
			return errors.New("invalid BENCH_DIAGNOSTICS_INTERVAL: must be between 1s and 1m")
		}
	}
	if s.explain {
		rate, err := strconv.ParseFloat(s.explainRate, 64)
		if err != nil || !(rate > 0 && rate <= 1) {
			return errors.New("invalid BENCH_EXPLAIN_SAMPLE_RATE: must be greater than zero and at most one")
		}
	}
	if s.profile == "off" {
		return nil
	}
	mode := protocol.Mode(s.profile)

	duration, err := time.ParseDuration(s.profileDuration)
	if err != nil || !mode.Valid() || !mode.ValidDuration(duration) {
		return errors.New("invalid BENCH_PROFILE or BENCH_PROFILE_DURATION")
	}

	window, _ := time.ParseDuration(s.duration)
	if duration+protocol.StartDelay+protocol.EndMargin > window {
		return errors.New("measurement must be at least two seconds longer than profiling")
	}
	return nil
}

// validateOutput checks report filenames and optional suite progress.
func (s settings) validateOutput() error {
	if s.output != "" && (filepath.Base(s.output) != s.output || s.output == "." || s.output == "..") {
		return errors.New("invalid BENCH_OUTPUT: must be a filename within BENCH_RESULTS_DIR")
	}
	if s.round == "" {
		return nil
	}
	current, total, ok := strings.Cut(s.round, "/")
	a, errA := strconv.Atoi(current)

	b, errB := strconv.Atoi(total)
	if !ok || errA != nil || errB != nil || a < 1 || b < 1 || a > 1000000 || b > 1000000 {
		return errors.New("invalid BENCH_ROUND: must have the form current/total (for example 1/6)")
	}

	if a > b {
		return errors.New("invalid BENCH_ROUND: current must not exceed total")
	}
	return nil
}

// loadSettings uses the calling Make target's environment.
func loadSettings() (settings, error) { return readSettings(os.Getenv) }
