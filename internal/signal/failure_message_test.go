package signal

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateFailureMessage(t *testing.T) {
	t.Parallel()
	t.Run("empty and Unicode text", func(t *testing.T) {
		t.Parallel()
		assert.NoError(t, ValidateFailureMessage(""))
		assert.NoError(t, ValidateFailureMessage("Backup failed: Zürich\nRetry\tneeded"))
		assert.NoError(t, ValidateFailureMessage(strings.Repeat("x", MaxFailureMessageBytes)))
	})
	t.Run("byte limit", func(t *testing.T) {
		t.Parallel()
		assert.ErrorIs(t, ValidateFailureMessage(strings.Repeat("x", MaxFailureMessageBytes+1)), ErrFailureMessageTooLarge)
	})
	t.Run("binary and control characters", func(t *testing.T) {
		t.Parallel()
		assert.ErrorIs(t, ValidateFailureMessage("\xff"), ErrInvalidFailureMessage)
		assert.ErrorIs(t, ValidateFailureMessage("a\x00b"), ErrInvalidFailureMessage)
		assert.ErrorIs(t, ValidateFailureMessage("\x1b[31m"), ErrInvalidFailureMessage)
	})
	t.Run("failure only", func(t *testing.T) {
		t.Parallel()
		assert.NoError(t, (RunReport{Action: RunFailure, FailureMessage: "Disk full"}).Validate())
		assert.ErrorIs(t, (RunReport{Action: RunStart, FailureMessage: "Disk full"}).Validate(), ErrInvalidFailureMessage)
		assert.ErrorIs(t, (RunReport{Action: RunSuccess, FailureMessage: "Disk full"}).Validate(), ErrInvalidFailureMessage)
	})
}
