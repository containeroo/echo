package signal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveRequestValidate(t *testing.T) {
	t.Parallel()

	t.Run("rejects invalid settings even with a valid schedule", func(t *testing.T) {
		t.Parallel()
		request := SaveRequest{Title: "Backup", ExpectedEvery: time.Hour, Limits: ExecutionLimits{MaxRuntime: time.Minute, RuntimeWarning: time.Minute}}
		var field *FieldError
		require.ErrorAs(t, request.Validate(), &field)
		assert.Equal(t, "runtime_warning", field.Field)
	})

	t.Run("rejects a digest on an unsecured signal", func(t *testing.T) {
		t.Parallel()
		request := SaveRequest{Title: "Backup", ExpectedEvery: time.Hour, PingTokenHash: []byte("invalid")}
		var field *FieldError
		require.ErrorAs(t, request.Validate(), &field)
		assert.Equal(t, "ping_token", field.Field)
	})
}

func TestValidatePingAlias(t *testing.T) {
	t.Parallel()

	t.Run("empty alias disables custom ping", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, validatePingAlias(""))
	})

	t.Run("readable name is valid", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, validatePingAlias("nightly-backup-1"))
	})

	t.Run("single digit is valid", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, validatePingAlias("1"))
	})

	t.Run("uppercase is rejected", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, validatePingAlias("Backup"), ErrInvalid)
	})

	t.Run("path separators are rejected", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, validatePingAlias("backup/daily"), ErrInvalid)
	})

	t.Run("leading hyphen is rejected", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, validatePingAlias("-backup"), ErrInvalid)
	})

	t.Run("trailing hyphen is rejected", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, validatePingAlias("backup-"), ErrInvalid)
	})

	t.Run("generated UUID namespace is reserved", func(t *testing.T) {
		t.Parallel()

		validatePingAliasErr := validatePingAlias("8f22c2c2-fdbc-4c16-a8a1-48ae7726799c")
		require.ErrorIs(t, validatePingAliasErr, ErrInvalid)
	})
}

func TestValidateReceiverAssignments(t *testing.T) {
	t.Parallel()

	t.Run("assigned receiver can be muted", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, validateReceiverAssignments(SaveRequest{
			Receivers:         []string{"a"},
			DisabledReceivers: []string{"a"},
		}))
	})

	t.Run("unassigned receiver cannot be muted", func(t *testing.T) {
		t.Parallel()

		assert.ErrorIs(t, validateReceiverAssignments(SaveRequest{
			Receivers:         []string{"a"},
			DisabledReceivers: []string{"b"},
		}), ErrInvalid)
	})
}
