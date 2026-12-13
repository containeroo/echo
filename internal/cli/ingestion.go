package cli

import (
	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/tinyflags"
)

// registerIngestionFlags configures optional durable ordinary-ping microbatching.
func registerIngestionFlags(tf *tinyflags.FlagSet, config *ingestion.Config) {
	defaults := ingestion.DefaultConfig()
	tf.IntVar(&config.Size, "ingestion-batch-size", defaults.Size, "Maximum ordinary pings per batch (0 disables batching)").
		Section(appkitconfig.SectionServer).
		Validate(tinyflags.Between(0, ingestion.MaxBatchSize)).
		Placeholder("N")
	tf.DurationVar(&config.Delay, "ingestion-batch-delay", defaults.Delay, "Maximum batch collection delay after the first ping").
		Section(appkitconfig.SectionServer).
		Validate(tinyflags.Between(ingestion.MinBatchDelay, ingestion.MaxBatchDelay)).
		Placeholder("DUR")
	tf.IntVar(&config.Workers, "ingestion-workers", defaults.Workers, "Maximum concurrent ingestion batches").
		Section(appkitconfig.SectionServer).
		Validate(tinyflags.Between(1, ingestion.MaxWorkers)).
		Placeholder("N")
	tf.IntVar(&config.QueueSize, "ingestion-queue-size", defaults.QueueSize, "Maximum waiting ordinary ping requests").
		Section(appkitconfig.SectionServer).
		Validate(tinyflags.Between(1, ingestion.MaxQueueSize)).
		Placeholder("N")
	tf.Validate(config.Validate)
}
