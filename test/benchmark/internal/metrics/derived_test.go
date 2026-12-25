package metrics

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDerivedMeasurements(t *testing.T) {
	t.Parallel()
	t.Run("batch size", func(t *testing.T) {
		t.Parallel()
		value, ok := MeanBatchSize.Value(map[string]float64{"echo_ingestion_batch_size_sum": 400, "echo_ingestion_batch_size_count": 4})
		assert.True(t, ok)
		assert.Equal(t, 100.0, value)
	})
	t.Run("queue wait milliseconds", func(t *testing.T) {
		t.Parallel()
		value, ok := MeanQueueWait.Value(map[string]float64{"echo_ingestion_queue_wait_seconds_sum": 0.4, "echo_ingestion_queue_wait_seconds_count": 4})
		assert.True(t, ok)
		assert.InDelta(t, 100.0, value, 0.000001)
	})
	t.Run("WAL sync duration", func(t *testing.T) {
		t.Parallel()
		value, ok := WALSyncDuration.Value(map[string]float64{"wal_sync_ms": 6, "wal_syncs": 2})
		assert.True(t, ok)
		assert.Equal(t, 3.0, value)
	})
	t.Run("missing WAL timing", func(t *testing.T) {
		t.Parallel()
		_, ok := WALWriteDuration.Value(map[string]float64{"wal_writes": 4})
		assert.False(t, ok)
	})
	t.Run("zero WAL operations", func(t *testing.T) {
		t.Parallel()
		_, ok := WALSyncDuration.Value(map[string]float64{"wal_sync_ms": 6, "wal_syncs": 0})
		assert.False(t, ok)
	})
}
