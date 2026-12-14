package signal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/pkg/protocol"
)

func TestRunStatistics(t *testing.T) {
	t.Parallel()

	t.Run("success rate and missing runtime", func(t *testing.T) {
		t.Parallel()

		assert.Zero(t, (RunStatistics{}).SuccessRate())
		assert.Equal(t, 75.0, (RunStatistics{Total: 4, Succeeded: 3}).SuccessRate())
		assert.Equal(t, "—", (Run{}).Duration(time.Now()))
	})

	t.Run("time windows", func(t *testing.T) {
		t.Parallel()

		window, err := ExecutionWindow("7d")
		require.NoError(t, err)
		assert.Equal(t, 7*24*time.Hour, window)
		_, err = ExecutionWindow("1y")
		assert.ErrorIs(t, err, protocol.ErrInvalidRun)
	})
}

func TestRunOutcome(t *testing.T) {
	t.Parallel()
	t.Run("stalls are terminal unmeasured executions", func(t *testing.T) {
		t.Parallel()
		assert.True(t, RunStalled.IsExpired())
		assert.True(t, RunTimedOut.IsExpired())
		assert.False(t, RunSucceeded.IsExpired())
		assert.Equal(t, "Stalled", RunStalled.Label())
	})
}
