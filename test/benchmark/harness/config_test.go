package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIngestionSettings(t *testing.T) {
	t.Parallel()

	t.Run("defaults match the production configuration", func(t *testing.T) {
		t.Parallel()
		s, err := readSettings(func(string) string { return "" })
		require.NoError(t, err)
		defaults := ingestion.DefaultConfig()
		assert.Equal(t, defaults.Size, s.batchSize)
		assert.Equal(t, defaults.Workers, s.workers)
		assert.Equal(t, defaults.QueueSize, s.queueSize)
		assert.Equal(t, defaults.Delay.String(), s.batchDelay)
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
	_, err := readSettings(func(name string) string { return values[name] })
	assert.Equal(t, config.Validate() == nil, err == nil)
}
