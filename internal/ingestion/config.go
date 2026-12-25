// Package ingestion owns the bounded queue and lifecycle of durable ping batches.
package ingestion

import (
	"fmt"
	"time"
)

const (
	// DefaultBatchSize defines the default batch size.
	DefaultBatchSize = 64
	// DefaultBatchDelay defines the default batch delay.
	DefaultBatchDelay = 2 * time.Millisecond
	// DefaultWorkers defines the default workers.
	DefaultWorkers = 2
	// DefaultQueueSize defines the default queue size.
	DefaultQueueSize = 4096
)

// Configuration bounds are shared by validation and the command-line flags.
const (
	MaxBatchSize  = 1024
	MinBatchDelay = time.Microsecond
	MaxBatchDelay = 100 * time.Millisecond
	MaxWorkers    = 32
	MaxQueueSize  = 65536
)

// Config controls the optional per-process ping batcher.
type Config struct {
	// Size is the maximum batch size; zero disables batching.
	Size int
	// Delay is the maximum collection window measured from the first request’s admission.
	Delay time.Duration
	// Workers bounds concurrent database batches.
	Workers int
	// QueueSize bounds the number of requests waiting for a worker.
	QueueSize int
}

// DefaultConfig returns balanced batching settings enabled by default.
func DefaultConfig() Config {
	return Config{
		Size:      DefaultBatchSize,
		Delay:     DefaultBatchDelay,
		Workers:   DefaultWorkers,
		QueueSize: DefaultQueueSize,
	}
}

// Validate rejects unbounded or inconsistent ingestion settings.
func (c *Config) Validate() error {
	if c.Size < 0 || c.Size > MaxBatchSize {
		return fmt.Errorf("ingestion batch size must be between 0 and %s", MaxBatchDelay)
	}

	if c.Delay < MinBatchDelay || c.Delay > MaxBatchDelay {
		return fmt.Errorf("ingestion batch delay must be between 1us and %s", MaxBatchDelay)
	}

	if c.Workers < 1 || c.Workers > MaxWorkers {
		return fmt.Errorf("ingestion workers must be between 1 and %d", MaxWorkers)
	}

	if c.QueueSize < max(1, c.Size) || c.QueueSize > MaxQueueSize {
		return fmt.Errorf("ingestion queue size must accommodate a batch and not exceed %s", MaxBatchDelay)
	}

	return nil
}

// ReportLimits sets optional shared report budgets per second across ingestion replicas.
type ReportLimits struct {
	// Signal caps reports per signal, including all aliases and execution actions.
	Signal int
	// Group caps aggregate reports from all signals in one group.
	Group int
}
