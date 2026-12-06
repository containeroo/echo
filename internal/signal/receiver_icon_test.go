package signal

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReceiverPreferences(t *testing.T) {
	t.Parallel()

	t.Run("defaults to both events", func(t *testing.T) {
		t.Parallel()

		r := Receiver{Kind: "webhook"}
		require.NoError(t, ValidateReceiverPreferences(r, testIconCatalog(t)))
	})

	t.Run("allows either event independently", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, ValidateReceiverPreferences(Receiver{SkipMissing: true}, testIconCatalog(t)))
		require.NoError(t, ValidateReceiverPreferences(Receiver{SkipRestored: true}, testIconCatalog(t)))
	})

	t.Run("rejects no notification events", func(t *testing.T) {
		t.Parallel()

		validationErr := ValidateReceiverPreferences(Receiver{SkipMissing: true, SkipRestored: true}, testIconCatalog(t))
		require.ErrorIs(t, validationErr, ErrInvalid)
	})

	t.Run("accepts catalog logo", func(t *testing.T) {
		t.Parallel()

		r := Receiver{Icon: "slack"}
		require.NoError(t, ValidateReceiverPreferences(r, testIconCatalog(t)))
	})

	t.Run("rejects arbitrary markup and unknown icons", func(t *testing.T) {
		t.Parallel()

		validationErr := ValidateReceiverPreferences(Receiver{Icon: "<svg onload=alert(1)>"}, testIconCatalog(t))
		require.Error(t, validationErr)
		require.Error(t, ValidateReceiverPreferences(Receiver{Icon: "not-an-icon"}, testIconCatalog(t)))
	})
}

func TestValidateReceiverAssignments(t *testing.T) {
	t.Parallel()
	t.Run("assigned receiver can be muted", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, ValidateReceiverAssignments(Record{
			Receivers: []string{"a"}, DisabledReceivers: []string{"a"},
		}))
	})
	t.Run("unassigned receiver cannot be muted", func(t *testing.T) {
		t.Parallel()
		assert.ErrorIs(t, ValidateReceiverAssignments(Record{
			Receivers: []string{"a"}, DisabledReceivers: []string{"b"},
		}), ErrInvalid)
	})
}
