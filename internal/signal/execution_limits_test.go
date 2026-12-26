package signal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateExecutionLimits(t *testing.T) {
	t.Parallel()

	t.Run("disabled limits preserve legacy behavior", func(t *testing.T) {
		t.Parallel()
		assert.NoError(t, (ExecutionLimits{}).Validate())
	})

	t.Run("independent warning without maximum runtime", func(t *testing.T) {
		t.Parallel()
		assert.NoError(t, (ExecutionLimits{RuntimeWarning: time.Minute}).Validate())
	})

	t.Run("all limits enabled", func(t *testing.T) {
		t.Parallel()
		record := ExecutionLimits{
			MaxRuntime:       10 * time.Minute,
			RuntimeWarning:   5 * time.Minute,
			HeartbeatTimeout: time.Minute,
			ProgressTimeout:  3 * time.Minute,
		}
		assert.NoError(t, record.Validate())
	})

	t.Run("warning must precede hard deadline", func(t *testing.T) {
		t.Parallel()
		var field *FieldError
		require.ErrorAs(t, (ExecutionLimits{MaxRuntime: time.Minute, RuntimeWarning: time.Minute}).Validate(), &field)
		assert.Equal(t, "runtime_warning", field.Field)
		require.ErrorAs(t, (ExecutionLimits{MaxRuntime: time.Minute, RuntimeWarning: 2 * time.Minute}).Validate(), &field)
		assert.Equal(t, "runtime_warning", field.Field)
	})

	t.Run("negative warning", func(t *testing.T) {
		t.Parallel()
		var field *FieldError
		require.ErrorAs(t, (ExecutionLimits{RuntimeWarning: -time.Second}).Validate(), &field)
		assert.Equal(t, "runtime_warning", field.Field)
	})

	t.Run("negative heartbeat timeout", func(t *testing.T) {
		t.Parallel()
		var field *FieldError
		require.ErrorAs(t, (ExecutionLimits{HeartbeatTimeout: -time.Second}).Validate(), &field)
		assert.Equal(t, "heartbeat_timeout", field.Field)
	})

	t.Run("negative progress timeout", func(t *testing.T) {
		t.Parallel()
		var field *FieldError
		require.ErrorAs(t, (ExecutionLimits{ProgressTimeout: -time.Second}).Validate(), &field)
		assert.Equal(t, "progress_timeout", field.Field)
	})
}
