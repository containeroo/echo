package signal

import (
	"testing"

	"github.com/containeroo/echo/internal/icon"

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

	t.Run("missing catalog rejects catalog selection without panicking", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, ValidateReceiverPreferences(Receiver{Icon: "slack"}, nil), ErrInvalid)
		require.NoError(t, ValidateReceiverPreferences(Receiver{}, nil))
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

func TestCustomReceiverIconPreferences(t *testing.T) {
	t.Parallel()

	t.Run("requires upload for new custom icon", func(t *testing.T) {
		t.Parallel()
		err := ValidateReceiverPreferences(Receiver{Icon: icon.Custom}, testIconCatalog(t))
		assert.ErrorIs(t, err, ErrInvalid)
	})

	t.Run("retains existing custom icon without upload", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, ValidateReceiverPreferences(Receiver{ID: "existing", Icon: icon.Custom}, testIconCatalog(t)))
	})

	t.Run("rejects upload for catalog icon", func(t *testing.T) {
		t.Parallel()
		err := ValidateReceiverPreferences(Receiver{Icon: "slack", IconData: []byte("image")}, testIconCatalog(t))
		assert.ErrorIs(t, err, ErrInvalid)
	})

	t.Run("accepts upload at size limit", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, ValidateReceiverPreferences(Receiver{Icon: icon.Custom, IconData: make([]byte, icon.MaxUploadBytes)}, testIconCatalog(t)))
	})

	t.Run("rejects oversized upload", func(t *testing.T) {
		t.Parallel()
		err := ValidateReceiverPreferences(Receiver{Icon: icon.Custom, IconData: make([]byte, icon.MaxUploadBytes+1)}, testIconCatalog(t))
		assert.ErrorIs(t, err, ErrInvalid)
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
