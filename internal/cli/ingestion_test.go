package cli

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestIngestionFlags(t *testing.T) {
	t.Parallel()
	t.Run("enabled by default", func(t *testing.T) {
		t.Parallel()
		flags, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo"}, "test")
		require.NoError(t, err)
		require.Equal(t, 64, flags.Ingestion.Size)
		require.Equal(t, 2*time.Millisecond, flags.Ingestion.Delay)
		require.Equal(t, 2, flags.Ingestion.Workers)
		require.Equal(t, 4096, flags.Ingestion.QueueSize)
	})
	t.Run("explicitly disabled", func(t *testing.T) {
		t.Parallel()
		flags, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--ingestion-batch-size=0"}, "test")
		require.NoError(t, err)
		require.Zero(t, flags.Ingestion.Size)
	})
	t.Run("enabled with explicit settings", func(t *testing.T) {
		t.Parallel()
		flags, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--ingestion-batch-size", "32", "--ingestion-workers", "2", "--ingestion-batch-delay", "1ms", "--ingestion-queue-size", "256"}, "test")
		require.NoError(t, err)
		require.Equal(t, 32, flags.Ingestion.Size)
		require.Equal(t, 2, flags.Ingestion.Workers)
		require.Equal(t, time.Millisecond, flags.Ingestion.Delay)
		require.Equal(t, 256, flags.Ingestion.QueueSize)
	})
	t.Run("reject inconsistent capacity", func(t *testing.T) {
		t.Parallel()
		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--ingestion-batch-size", "32", "--ingestion-queue-size", "16"}, "test")
		require.Error(t, err)
	})
}

func TestIngestionEnvironment(t *testing.T) {
	t.Setenv("ECHO__INGESTION_BATCH_SIZE", "128")
	t.Setenv("ECHO__INGESTION_BATCH_DELAY", "5ms")
	t.Setenv("ECHO__INGESTION_WORKERS", "1")
	t.Setenv("ECHO__INGESTION_QUEUE_SIZE", "8192")
	flags, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo"}, "test")
	require.NoError(t, err)
	require.Equal(t, 128, flags.Ingestion.Size)
	require.Equal(t, 5*time.Millisecond, flags.Ingestion.Delay)
	require.Equal(t, 1, flags.Ingestion.Workers)
	require.Equal(t, 8192, flags.Ingestion.QueueSize)
}
