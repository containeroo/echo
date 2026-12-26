package configuration

import (
	"encoding/json"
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
		var record signal.SaveRequest
		require.NoError(t, e.apply(&record))

		assert.Equal(t, 2*time.Hour, record.Limits.MaxRuntime)
		assert.Equal(t, 30*time.Minute, record.Limits.RuntimeWarning)
		assert.Equal(t, 2*time.Minute, record.Limits.HeartbeatTimeout)
		assert.Equal(t, 10*time.Minute, record.Limits.ProgressTimeout)
	})

	t.Run("empty durations disable limits", func(t *testing.T) {
		t.Parallel()

		record := signal.SaveRequest{
			Limits: signal.ExecutionLimits{
				MaxRuntime:       time.Hour,
				RuntimeWarning:   time.Minute,
				HeartbeatTimeout: time.Minute,
				ProgressTimeout:  time.Minute,
			},
		}
		require.NoError(t, (Execution{}).apply(&record))
		assert.Equal(t, signal.SaveRequest{}, record)
	})

	t.Run("rejects invalid maximum runtime", func(t *testing.T) {
		t.Parallel()

		var record signal.SaveRequest
		require.ErrorContains(t, (Execution{MaxRuntime: "invalid"}).apply(&record), "max-runtime")
	})

	t.Run("rejects invalid runtime warning", func(t *testing.T) {
		t.Parallel()

		var record signal.SaveRequest
		require.ErrorContains(t, (Execution{RuntimeWarning: "invalid"}).apply(&record), "runtime-warning")
	})

	t.Run("rejects invalid heartbeat timeout", func(t *testing.T) {
		t.Parallel()

		var record signal.SaveRequest
		require.ErrorContains(t, (Execution{HeartbeatTimeout: "invalid"}).apply(&record), "heartbeat-timeout")
	})

	t.Run("does not partially modify record when progress timeout is invalid", func(t *testing.T) {
		t.Parallel()

		record := signal.SaveRequest{Limits: signal.ExecutionLimits{MaxRuntime: time.Hour}}
		e := Execution{
			MaxRuntime:       "2h",
			RuntimeWarning:   "30m",
			HeartbeatTimeout: "2m",
			ProgressTimeout:  "invalid",
		}
		require.ErrorContains(t, e.apply(&record), "progress-timeout")
		assert.Equal(t, signal.SaveRequest{Limits: signal.ExecutionLimits{MaxRuntime: time.Hour}}, record)
	})
}

func TestExecutionDegradation(t *testing.T) {
	t.Parallel()
	t.Run("maps deployment configuration", func(t *testing.T) {
		t.Parallel()
		var record signal.SaveRequest
		e := Execution{DegradationPercent: 50, DegradationMinimum: "10s", DegradationConsecutive: 3}
		require.NoError(t, e.apply(&record))
		assert.Equal(t, signal.DegradationPolicy{Percent: 50, Minimum: 10 * time.Second, Consecutive: 3}, record.Degradation)
	})
	t.Run("omitted settings do not change legacy configuration fingerprints", func(t *testing.T) {
		t.Parallel()
		encoded, err := json.Marshal(Execution{})
		require.NoError(t, err)
		assert.NotContains(t, string(encoded), "Degradation")
	})
	t.Run("invalid threshold does not modify the record", func(t *testing.T) {
		t.Parallel()
		record := signal.SaveRequest{Limits: signal.ExecutionLimits{MaxRuntime: time.Hour}}
		require.Error(t, (Execution{MaxRuntime: "2h", DegradationMinimum: "invalid"}).apply(&record))
		assert.Equal(t, time.Hour, record.Limits.MaxRuntime)
	})
}
