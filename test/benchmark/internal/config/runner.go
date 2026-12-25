// Package config defines validated benchmark settings independently of the CLI.
package config

import (
	"time"

	"github.com/containeroo/echo/internal/ingestion"
)

const (
	// DefaultConcurrency is the default number of concurrent HTTP requests.
	DefaultConcurrency = 64
	// MaxConcurrency bounds simultaneous HTTP requests.
	MaxConcurrency = 65_536
	// DefaultDuration is the default measured admission window.
	DefaultDuration = 30 * time.Second
	// DefaultWarmup is the default unmeasured warmup window.
	DefaultWarmup = 5 * time.Second
	// OutageStartDelay lets measured traffic begin before outage admission.
	OutageStartDelay = time.Second
	// MaxOutageSignals bounds the additional waiting population.
	MaxOutageSignals = 1000000
)

// Replica keeps each listener and its corresponding diagnostics together.
type Replica struct {
	// URL is the application listener.
	URL string
	// MetricsURL is the management metrics endpoint.
	MetricsURL string
	// Container identifies the optional Docker container.
	Container string
}

// Observer identifies a non-ingestion Echo process included in diagnostics.
type Observer struct {
	// MetricsURL identifies its management metrics endpoint.
	MetricsURL string
	// Container identifies its optional Docker container.
	Container string
}

// Workload controls the HTTP load generator.
type Workload struct {
	// Burst schedules one ping per signal.
	Burst bool
	// ClientNetwork selects the Docker fixture network; empty runs on the host.
	ClientNetwork string
	// ClientImage identifies the disposable native worker image.
	ClientImage string
	// ClientContainer names the disposable worker for cleanup.
	ClientContainer string
	// IDsFile contains one permanent signal UUID per line.
	IDsFile string
	// Concurrency bounds the number of simultaneous requests.
	Concurrency int
	// Duration is the measured request admission window.
	Duration time.Duration
	// Warmup is the unmeasured admission window.
	Warmup time.Duration
}

// Database identifies optional diagnostics and records fixture metadata.
type Database struct {
	// Container identifies the disposable PostgreSQL container.
	Container string
	// Connections records the total configured connection pool budget.
	Connections int
	// Image records the PostgreSQL image.
	Image string
	// PingHistoryLimit records the per-signal count limit; zero disables count retention.
	PingHistoryLimit int
	// HistoryPerSignal records the number of pre-seeded ordinary pings per signal.
	HistoryPerSignal int
	// ScatterHistory interleaves expired and recent events in insertion order.
	ScatterHistory bool
	// ExpiredHistoryPerSignal seeds ordinary pings older than the history retention period.
	ExpiredHistoryPerSignal int
	// EventAgeIndex records the global event timestamp index selected by the fixture.
	EventAgeIndex string
	// AnalyzeAfterWarmup refreshes fixture statistics before the measured phase.
	AnalyzeAfterWarmup bool
	// ExplainSampleRate records the server-side plan sampling fraction (zero disables).
	ExplainSampleRate float64
}

// Outage controls the optional scheduler outage experiment.
type Outage struct {
	// Signals is the number of waiting signals made overdue.
	Signals int
	// SchedulerBatchSize records the fixture transaction limit; zero means unspecified.
	SchedulerBatchSize int
	// ExpectedBatchSize optionally verifies minimum scheduler processing calls.
	ExpectedBatchSize int
}

// Config describes the workload and isolated application endpoints.
type Config struct {
	// Replicas identifies instances in listener order.
	Replicas []Replica
	// Observers include server and worker processes that do not receive benchmark pings.
	Observers []Observer
	// Workload controls request generation.
	Workload Workload
	// Database describes the optional database fixture.
	Database Database
	// Ingestion records the fixture batching settings.
	Ingestion ingestion.Config
	// Outage describes the optional scheduler experiment.
	Outage Outage
	// Profiling selects an optional private Go runtime capture.
	Profiling Profiling
	// DiagnosticsInterval enables extended PostgreSQL diagnostics when positive.
	DiagnosticsInterval time.Duration
	// Summary limits console output to a compact verified result.
	Summary bool
	// Report selects the console presentation.
	Report ReportMode
	// SQLWidth limits displayed SQL snippets.
	SQLWidth int
	// OutputFile optionally stores verified JSON results.
	OutputFile string
	// Revision identifies the source revision and dirty status.
	Revision string
	// Topology identifies the measured deployment layout.
	Topology string
	// ProcessCount records the total number of Echo processes.
	ProcessCount int
	// CPUsPerProcess records the Docker CPU limit for each Echo process.
	CPUsPerProcess string
	// MemoryPerProcess records the Docker memory limit for each Echo process.
	MemoryPerProcess string
}

// ApplicationURLs returns application listeners in replica order.
func (c Config) ApplicationURLs() []string {
	urls := make([]string, len(c.Replicas))

	for i, replica := range c.Replicas {
		urls[i] = replica.URL
	}

	return urls
}

// ContainerNames returns diagnostic container names in replica order, or nil when disabled.
func (c Config) ContainerNames() []string {
	if c.Database.Container == "" {
		return nil
	}

	names := make([]string, len(c.Replicas))
	for i, replica := range c.Replicas {
		names[i] = replica.Container
	}

	for _, observer := range c.Observers {
		names = append(names, observer.Container)
	}

	return names
}
