package ingestion

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdaptiveCollection(t *testing.T) {
	t.Parallel()

	t.Run("sparse traffic shortens the wait and bursts restore it", func(t *testing.T) {
		t.Parallel()
		config := DefaultConfig()
		q := Queue{config: config, window: config.Delay}
		for range 10 {
			q.adjustWindow(1)
		}
		assert.Equal(t, config.Delay/8, q.window)
		q.adjustWindow(config.Size / 2)
		assert.Equal(t, config.Delay/4, q.window)
		q.adjustWindow(config.Size)
		assert.Equal(t, config.Delay, q.window)
	})

	t.Run("minimum delay never rounds down to zero", func(t *testing.T) {
		t.Parallel()
		config := DefaultConfig()
		config.Delay = MinBatchDelay
		q := Queue{config: config, window: config.Delay}
		q.adjustWindow(1)
		assert.Equal(t, MinBatchDelay, q.window)
	})

	t.Run("time queued counts toward the collection window", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			config := DefaultConfig()
			q := Queue{
				config:  config,
				window:  config.Delay,
				pending: make(chan request, config.Size),
			}
			timer := time.NewTimer(config.Delay)
			defer timer.Stop()

			start := time.Now()
			q.pending <- request{queuedAt: start}
			time.Sleep(config.Delay / 2)
			require.Len(t, q.nextBatch(t.Context(), nil, timer), 1)
			assert.Equal(t, config.Delay, time.Since(start))

			// An expired first request still takes ready neighbors along without waiting.
			q.pending <- request{queuedAt: start}
			q.pending <- request{queuedAt: time.Now()}
			require.Len(t, q.nextBatch(t.Context(), nil, timer), 2)
			assert.Equal(t, config.Delay, time.Since(start))
		})
	})
}
