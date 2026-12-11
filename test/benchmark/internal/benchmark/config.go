// Package benchmark measures acknowledged and committed Echo pings.
package benchmark

import (
	"errors"
	"fmt"
	"time"
)

const (
	// DefaultConcurrency is the default number of concurrent HTTP requests.
	DefaultConcurrency = 64
	// MaxConcurrency bounds the number of simultaneous HTTP requests.
	MaxConcurrency = 4096
	// DefaultDuration is the default measurement admission window.
	DefaultDuration = 30 * time.Second
	// DefaultWarmup is the default unmeasured connection warmup window.
	DefaultWarmup = 5 * time.Second
)

// Config describes the workload and the isolated application endpoints.
type Config struct {
	// URL is the application listener URL.
	URL string
	// MetricsURL is the management metrics URL.
	MetricsURL string
	// IDsFile contains one permanent signal UUID per line.
	IDsFile string
	// Concurrency limits simultaneous requests.
	Concurrency int
	// Duration is the measured request admission window.
	Duration time.Duration
	// Warmup is the unmeasured request admission window.
	Warmup time.Duration
	// OutageSignals is the number of additional waiting signals made overdue during measurement.
	OutageSignals int
	// ExpectedBatchSize optionally verifies the minimum number of scheduler processing calls.
	ExpectedBatchSize int
	// OutputFile optionally stores a verified benchmark as JSON.
	OutputFile string
	// EchoContainer identifies the disposable application container for Docker stats.
	EchoContainer string
	// PostgresContainer identifies the disposable database container for diagnostics.
	PostgresContainer string
	// DatabaseConnections records the fixture's configured pool limit.
	DatabaseConnections int
	// PostgresImage records the fixture's PostgreSQL image.
	PostgresImage string
	// Revision records the source revision and dirty status.
	Revision string
}

// Validate checks the required endpoints and workload bounds.
func (c *Config) Validate() error {
	if c.URL == "" || c.MetricsURL == "" || c.IDsFile == "" {
		return errors.New("application URL, metrics URL and signal ID file are required")
	}
	if c.Concurrency < 1 || c.Concurrency > MaxConcurrency {
		return fmt.Errorf("concurrency must be between 1 and %d", MaxConcurrency)
	}
	if (c.EchoContainer == "") != (c.PostgresContainer == "") {
		return errors.New("both Docker container names are required for resource diagnostics")
	}
	if c.DatabaseConnections < 0 {
		return errors.New("database connections cannot be negative")
	}
	if c.OutageSignals < 0 || c.OutageSignals > 1000000 {
		return errors.New("outage signals must be between 0 and 1000000")
	}
	if c.OutageSignals > 0 && (c.PostgresContainer == "" || c.Duration <= outageStartDelay) {
		return errors.New("outage workload requires Docker and a duration longer than the outage start delay")
	}
	if c.ExpectedBatchSize < 0 || (c.ExpectedBatchSize > 0 && c.OutageSignals == 0) {
		return errors.New("expected batch size must be nonnegative and requires an outage workload when enabled")
	}
	if c.Duration <= 0 || c.Warmup < 0 {
		return errors.New("duration must be positive and warmup must be nonnegative")
	}
	return nil
}
