package cli

import (
	"time"

	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/tinyflags"
)

// registerIngestionFlags configures optional durable ordinary-ping microbatching.
func registerIngestionFlags(tf *tinyflags.FlagSet, config *ingestion.Config) {
	defaults := ingestion.DefaultConfig()
	tf.IntVar(&config.Size, "ingestion-batch-size", defaults.Size, "Maximum ordinary pings per batch (0 disables batching)").
		Section(appkitconfig.SectionServer).
		Validate(tinyflags.Between(0, 128)).
		Placeholder("N")
	tf.DurationVar(&config.Delay, "ingestion-batch-delay", defaults.Delay, "Maximum batch collection delay after the first ping").
		Section(appkitconfig.SectionServer).
		Validate(tinyflags.
			Between(time.Microsecond, 100*time.Millisecond)).
		Placeholder("DUR")
	tf.IntVar(&config.Workers, "ingestion-workers", defaults.Workers, "Maximum concurrent ingestion batches").
		Section(appkitconfig.SectionServer).
		Validate(tinyflags.Between(1, 32)).
		Placeholder("N")
	tf.IntVar(&config.QueueSize, "ingestion-queue-size", defaults.QueueSize, "Maximum waiting ordinary ping requests").
		Section(appkitconfig.SectionServer).
		Validate(tinyflags.Between(1, 65536)).
		Placeholder("N")
	tf.Validate(config.Validate)
}
