package harness

import (
	"strconv"
	"testing"
	"time"

	"github.com/containeroo/tinyflags"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/test/benchmark/internal/config"
)

func TestIngestionSettings(t *testing.T) {
	t.Parallel()

	t.Run("defaults match the production configuration", func(t *testing.T) {
		t.Parallel()

		s, err := parseSettings(nil, func(string) string { return "" })
		require.NoError(t, err)
		defaults := ingestion.DefaultConfig()
		assert.Equal(t, defaults.Size, s.BatchSize)
		assert.Equal(t, defaults.Workers, s.Workers)
		assert.Equal(t, defaults.QueueSize, s.QueueSize)
		assert.Equal(t, defaults.Delay, s.BatchDelay)
	})

	t.Run("maximum supported configuration", func(t *testing.T) {
		t.Parallel()
		checkIngestionSettings(t, ingestion.Config{
			Size:      ingestion.MaxBatchSize,
			Workers:   ingestion.MaxWorkers,
			QueueSize: ingestion.MaxQueueSize,
			Delay:     ingestion.MaxBatchDelay,
		})
	})

	t.Run("oversized batch", func(t *testing.T) {
		t.Parallel()
		checkIngestionSettings(t, ingestion.Config{
			Size:      ingestion.MaxBatchSize + 1,
			Workers:   1,
			QueueSize: ingestion.MaxBatchSize + 1,
			Delay:     time.Millisecond,
		})
	})

	t.Run("too many workers", func(t *testing.T) {
		t.Parallel()
		checkIngestionSettings(t, ingestion.Config{
			Size:      1,
			Workers:   ingestion.MaxWorkers + 1,
			QueueSize: 1,
			Delay:     time.Millisecond,
		})
	})

	t.Run("oversized queue", func(t *testing.T) {
		t.Parallel()
		checkIngestionSettings(t, ingestion.Config{
			Size:      1,
			Workers:   1,
			QueueSize: ingestion.MaxQueueSize + 1,
			Delay:     time.Millisecond,
		})
	})

	t.Run("queue cannot hold a batch", func(t *testing.T) {
		t.Parallel()
		checkIngestionSettings(t, ingestion.Config{
			Size:      2,
			Workers:   1,
			QueueSize: 1,
			Delay:     time.Millisecond,
		})
	})
}

// checkIngestionSettings ensures benchmark preflight accepts the same configuration as Echo.
func checkIngestionSettings(t *testing.T, config ingestion.Config) {
	t.Helper()
	values := map[string]string{
		"BENCH_INGESTION_BATCH_SIZE":  strconv.Itoa(config.Size),
		"BENCH_INGESTION_WORKERS":     strconv.Itoa(config.Workers),
		"BENCH_INGESTION_QUEUE_SIZE":  strconv.Itoa(config.QueueSize),
		"BENCH_INGESTION_BATCH_DELAY": config.Delay.String(),
	}

	_, err := parseSettings(nil, func(name string) string { return values[name] })
	assert.Equal(t, config.Validate() == nil, err == nil)
}

func TestParseSettings(t *testing.T) {
	t.Parallel()

	t.Run("environment and explicit overrides", func(t *testing.T) {
		t.Parallel()

		values := map[string]string{
			"BENCH_SIGNALS":     "123",
			"BENCH_CONCURRENCY": "64",
			"BENCH_SUMMARY":     "true",
			"BENCH_DURATION":    "",
		}

		args := []string{
			"--concurrency", "128",
			"--summary=false",
		}

		s, err := parseSettings(args, func(name string) string { return values[name] })
		require.NoError(t, err)
		assert.Equal(t, 123, s.Signals)
		assert.Equal(t, 128, s.Concurrency)
		assert.False(t, s.Summary)
		assert.Equal(t, 30*time.Second, s.Duration)
	})

	t.Run("unknown flag", func(t *testing.T) {
		t.Parallel()

		_, err := parseSettings([]string{"--unknown"}, func(string) string { return "" })
		require.Error(t, err)
	})

	t.Run("invalid pool budget", func(t *testing.T) {
		t.Parallel()

		args := []string{
			"--layout", "split",
			"--replicas", "3",
			"--db-connections", "10",
		}

		_, err := parseSettings(args, func(string) string { return "" })
		require.ErrorContains(t, err, "pool budget")
	})
}

// parseSettings parses flags and the existing BENCH_* environment before allocating Docker resources.
func parseSettings(args []string, lookup func(string) string) (config.Harness, error) {
	var s config.Harness

	tf := tinyflags.NewFlagSet("echo-benchmark-harness", tinyflags.ContinueOnError)
	registerSettings(tf, &s, lookup)

	if err := tf.Parse(args); err != nil {
		return s, err
	}

	return s, nil
}

// TestWALCompression checks the PostgreSQL default, environment and CLI validation.
func TestWALCompression(t *testing.T) {
	t.Parallel()

	t.Run("unset preserves the server default", func(t *testing.T) {
		t.Parallel()

		settings, err := parseSettings(nil, func(string) string { return "" })
		require.NoError(t, err)

		assert.Equal(t, config.WALCompressionDefault, settings.WALCompression)
	})

	t.Run("environment binds the typed setting", func(t *testing.T) {
		t.Parallel()

		values := map[string]string{"BENCH_WAL_COMPRESSION": "lz4"}
		settings, err := parseSettings(nil, func(name string) string { return values[name] })
		require.NoError(t, err)

		assert.Equal(t, config.WALCompressionLZ4, settings.WALCompression)
	})

	t.Run("explicit off overrides the environment", func(t *testing.T) {
		t.Parallel()

		values := map[string]string{"BENCH_WAL_COMPRESSION": "on"}
		settings, err := parseSettings([]string{"--wal-compression=off"}, func(name string) string { return values[name] })
		require.NoError(t, err)

		assert.Equal(t, config.WALCompressionOff, settings.WALCompression)
	})

	t.Run("unknown algorithm is rejected", func(t *testing.T) {
		t.Parallel()

		_, err := parseSettings([]string{"--wal-compression=gzip"}, func(string) string { return "" })
		require.Error(t, err)
	})
}
