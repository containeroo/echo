package config

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/containeroo/echo/internal/signal"
)

// Validate checks required endpoints and workload bounds.
func (c Config) Validate() error {
	if len(c.Replicas) == 0 || c.Workload.IDsFile == "" {
		return errors.New("application URL, metrics URL and signal ID file are required")
	}

	if c.ProcessCount != 0 && c.ProcessCount != len(c.Replicas)+len(c.Observers) {
		return errors.New("process count must match ingestion and observer processes")
	}

	if err := c.validateReplicas(); err != nil {
		return err
	}

	if c.Workload.Concurrency < 1 || c.Workload.Concurrency > MaxConcurrency {
		return fmt.Errorf("concurrency must be between 1 and %d", MaxConcurrency)
	}

	if c.Database.Connections < 0 {
		return errors.New("database connections cannot be negative")
	}

	if err := c.validatePhases(); err != nil {
		return err
	}

	if c.Ingestion.Size != 0 {
		if err := c.Ingestion.Validate(); err != nil {
			return err
		}
	}

	return c.validateOptions()
}

// validatePhases checks the fixture and timing before starting the load client.
func (c Config) validatePhases() error {
	if c.Workload.Burst {
		if c.Database.Container == "" {
			return errors.New("burst verification requires a PostgreSQL container")
		}

		if err := validateBurst(
			c.Workload.Warmup,
			c.Outage.Signals,
			c.Database.PingHistoryLimit,
			c.Database.HistoryPerSignal,
			c.Database.ExpiredHistoryPerSignal,
		); err != nil {
			return err
		}
	}

	if c.Workload.Duration <= 0 || c.Workload.Warmup < 0 {
		return errors.New("duration must be positive and warmup must be nonnegative")
	}

	return nil
}

// validateBurst keeps each signal's first measured ping at sequence one.
func validateBurst(warmup time.Duration, outages, limit, recent, expired int) error {
	if limit <= 0 || warmup != 0 || outages != 0 || recent != 0 || expired != 0 {
		return errors.New("burst requires an empty ring fixture without warmup or outages")
	}

	return nil
}

// validateReplicas rejects duplicate endpoints and incomplete diagnostic configuration.
func (c Config) validateReplicas() error {
	urls := make(map[string]bool, len(c.Replicas))
	metrics := make(map[string]bool, len(c.Replicas))
	containers := make(map[string]bool, len(c.Replicas))

	for _, replica := range c.Replicas {
		if replica.URL == "" || replica.MetricsURL == "" {
			return errors.New("replica endpoints must be distinct and nonempty")
		}

		if urls[replica.URL] || metrics[replica.MetricsURL] {
			return errors.New("replica endpoints must be distinct and nonempty")
		}

		urls[replica.URL] = true
		metrics[replica.MetricsURL] = true

		if (replica.Container == "") != (c.Database.Container == "") {
			return errors.New("both Docker container names are required for resource diagnostics")
		}

		if replica.Container == "" {
			continue
		}

		if containers[replica.Container] {
			return errors.New("replica endpoints must be distinct and nonempty")
		}

		containers[replica.Container] = true
	}

	return c.validateObservers(metrics, containers)
}

// validateObservers checks independent diagnostics against the already registered listeners.
func (c Config) validateObservers(metrics, containers map[string]bool) error {
	for _, observer := range c.Observers {
		if observer.MetricsURL == "" || metrics[observer.MetricsURL] {
			return errors.New("metrics endpoints must be distinct and nonempty")
		}

		metrics[observer.MetricsURL] = true

		if (observer.Container == "") != (c.Database.Container == "") {
			return errors.New("both Docker container names are required for resource diagnostics")
		}

		if observer.Container != "" && containers[observer.Container] {
			return errors.New("replica endpoints must be distinct and nonempty")
		}

		containers[observer.Container] = true
	}

	return nil
}

// validateOutage checks population, timing and scheduler verification settings.
func (c Config) validateOutage() error {
	if c.Outage.Signals < 0 || c.Outage.Signals > MaxOutageSignals {
		return fmt.Errorf("outage signals must be between 0 and %d", MaxOutageSignals)
	}

	if c.Outage.Signals > 0 && (c.Database.Container == "" || c.Workload.Duration <= OutageStartDelay) {
		return errors.New("outage workload requires Docker and a duration longer than the outage start delay")
	}

	if c.Outage.SchedulerBatchSize < 0 || c.Outage.SchedulerBatchSize > signal.MaxSchedulerBatchSize {
		return fmt.Errorf("scheduler batch size metadata must be between 0 and %d", signal.MaxSchedulerBatchSize)
	}

	if c.Outage.ExpectedBatchSize < 0 || (c.Outage.ExpectedBatchSize > 0 && c.Outage.Signals == 0) {
		return errors.New("expected batch size must be nonnegative and requires an outage workload when enabled")
	}
	return nil
}

// validateFixture checks history and query-plan settings for the disposable database.
func (d Database) validateFixture() error {
	if err := d.validateEventIndexExperiment(); err != nil {
		return err
	}

	if d.PingHistoryLimit < 0 || d.PingHistoryLimit > 1000000 {
		return errors.New("ping history limit must be between 0 and 1000000")
	}

	if d.PingHistoryLimit > 0 && d.Container == "" {
		return errors.New("ping history limit requires the disposable database fixture")
	}

	if d.HistoryPerSignal < 0 || d.HistoryPerSignal > 1000 {
		return errors.New("history per signal must be between 0 and 1000")
	}

	rate := d.ExplainSampleRate
	if math.IsNaN(rate) || rate < 0 || rate > 1 {
		return errors.New("explain sample rate must be between 0 and 1")
	}

	if d.Container == "" && (d.HistoryPerSignal > 0 || d.AnalyzeAfterWarmup || rate > 0) {
		return errors.New("history seeding, post-warmup analysis and live plans require a PostgreSQL Docker fixture")
	}

	return nil
}

// validateEventIndexExperiment isolates expired history cleanup from count-based pruning.
func (d Database) validateEventIndexExperiment() error {
	if d.EventAgeIndex != "" && d.EventAgeIndex != "btree" && d.EventAgeIndex != "brin" {
		return errors.New("event age index must be btree or brin")
	}

	if d.ExpiredHistoryPerSignal < 0 || d.ExpiredHistoryPerSignal > 1000 {
		return errors.New("expired history per signal must be between 0 and 1000")
	}

	if d.ScatterHistory && (d.HistoryPerSignal == 0 || d.ExpiredHistoryPerSignal == 0) {
		return errors.New("scattered history requires both recent and expired pings")
	}

	if d.ExpiredHistoryPerSignal > 0 && d.PingHistoryLimit > 0 {
		return errors.New("expired history experiments require count retention to be disabled")
	}

	if d.Container == "" && (d.EventAgeIndex == "brin" || d.ExpiredHistoryPerSignal > 0) {
		return errors.New("event index experiments require the disposable PostgreSQL fixture")
	}

	return nil
}

// validateDiagnostics bounds sampling overhead and validates fixture settings.
func (c Config) validateDiagnostics() error {
	if err := c.Database.validateFixture(); err != nil {
		return err
	}

	if c.DiagnosticsInterval == 0 {
		return nil
	}

	if c.Database.Container == "" {
		return errors.New("extended diagnostics require a PostgreSQL Docker container")
	}

	if c.DiagnosticsInterval < time.Second || c.DiagnosticsInterval > time.Minute {
		return errors.New("diagnostics interval must be between 1s and 1m (zero disables)")
	}

	return nil
}

// validateOptions checks independent diagnostic and outage settings.
func (c Config) validateOptions() error {
	if err := c.validateClient(); err != nil {
		return err
	}

	if err := c.validateDiagnostics(); err != nil {
		return err
	}

	if err := c.validateOutage(); err != nil {
		return err
	}

	return c.Profiling.Validate(c.Workload.Duration, c.OutputFile)
}

// validateClient requires an isolated Docker fixture and complete remote client configuration.
func (c Config) validateClient() error {
	w := c.Workload
	if w.ClientNetwork == "" && w.ClientImage == "" && w.ClientContainer == "" {
		return nil
	}

	if w.ClientNetwork == "" || w.ClientImage == "" || w.ClientContainer == "" || c.Database.Container == "" {
		return errors.New("docker client requires a fixture network, image, container and PostgreSQL container")
	}

	return nil
}
