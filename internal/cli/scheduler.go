package cli

import (
	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/tinyflags"
)

// registerSchedulerFlags binds the scheduler transaction capacity.
func registerSchedulerFlags(tf *tinyflags.FlagSet, size *int) {
	tf.IntVar(size, "scheduler-batch-size", signal.DefaultSchedulerBatchSize, "Maximum distinct signals processed per scheduler transaction").
		Section(appkitconfig.SectionServer).
		Validate(tinyflags.Between(1, signal.MaxSchedulerBatchSize)).
		Placeholder("N")
}
