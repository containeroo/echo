package cli

import (
	"slices"
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/require"
)

func TestSchedulerBatchSize(t *testing.T) {
	t.Parallel()
	base := []string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo"}
	t.Run("default", func(t *testing.T) {
		t.Parallel()
		flags, err := Parse(base, "test")
		require.NoError(t, err)
		require.Equal(t, 256, flags.SchedulerBatchSize)
		require.Equal(t, signal.DefaultSchedulerBatchSize, flags.SchedulerBatchSize)
	})
	t.Run("explicit", func(t *testing.T) {
		t.Parallel()
		flags, err := Parse(slices.Concat(base, []string{"--scheduler-batch-size=1024"}), "test")
		require.NoError(t, err)
		require.Equal(t, 1024, flags.SchedulerBatchSize)
	})
	t.Run("zero", func(t *testing.T) {
		t.Parallel()
		_, err := Parse(slices.Concat(base, []string{"--scheduler-batch-size=0"}), "test")
		require.Error(t, err)
	})
	t.Run("above maximum", func(t *testing.T) {
		t.Parallel()
		_, err := Parse(slices.Concat(base, []string{"--scheduler-batch-size=1025"}), "test")
		require.Error(t, err)
	})
}

func TestSchedulerBatchSizeEnvironment(t *testing.T) {
	t.Setenv("ECHO__SCHEDULER_BATCH_SIZE", "512")
	flags, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo"}, "test")
	require.NoError(t, err)
	require.Equal(t, 512, flags.SchedulerBatchSize)
}
