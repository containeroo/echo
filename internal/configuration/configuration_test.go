package configuration

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExecutionApply(t *testing.T) {
	t.Parallel()

	t.Run("maps all execution durations", func(t *testing.T) {
		t.Parallel()

		e := Execution{
			MaxRuntime:       "2h",
			RuntimeWarning:   "30m",
			HeartbeatTimeout: "2m",
			ProgressTimeout:  "10m",
		}
		var record signal.Record
		require.NoError(t, e.apply(&record))

		assert.Equal(t, 2*time.Hour, record.MaxRuntime)
		assert.Equal(t, 30*time.Minute, record.RuntimeWarning)
		assert.Equal(t, 2*time.Minute, record.HeartbeatTimeout)
		assert.Equal(t, 10*time.Minute, record.ProgressTimeout)
	})

	t.Run("empty durations disable limits", func(t *testing.T) {
		t.Parallel()

		record := signal.Record{
			MaxRuntime:       time.Hour,
			RuntimeWarning:   time.Minute,
			HeartbeatTimeout: time.Minute,
			ProgressTimeout:  time.Minute,
		}
		require.NoError(t, (Execution{}).apply(&record))
		assert.Equal(t, signal.Record{}, record)
	})

	t.Run("rejects invalid maximum runtime", func(t *testing.T) {
		t.Parallel()

		var record signal.Record
		require.ErrorContains(t, (Execution{MaxRuntime: "invalid"}).apply(&record), "max-runtime")
	})

	t.Run("rejects invalid runtime warning", func(t *testing.T) {
		t.Parallel()

		var record signal.Record
		require.ErrorContains(t, (Execution{RuntimeWarning: "invalid"}).apply(&record), "runtime-warning")
	})

	t.Run("rejects invalid heartbeat timeout", func(t *testing.T) {
		t.Parallel()

		var record signal.Record
		require.ErrorContains(t, (Execution{HeartbeatTimeout: "invalid"}).apply(&record), "heartbeat-timeout")
	})

	t.Run("does not partially modify record when progress timeout is invalid", func(t *testing.T) {
		t.Parallel()

		record := signal.Record{MaxRuntime: time.Hour}
		e := Execution{
			MaxRuntime:       "2h",
			RuntimeWarning:   "30m",
			HeartbeatTimeout: "2m",
			ProgressTimeout:  "invalid",
		}
		require.ErrorContains(t, e.apply(&record), "progress-timeout")
		assert.Equal(t, signal.Record{MaxRuntime: time.Hour}, record)
	})
}
