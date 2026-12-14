package protocol

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateMessage(t *testing.T) {
	t.Parallel()

	t.Run("empty and Unicode text", func(t *testing.T) {
		t.Parallel()

		assert.NoError(t, ValidateMessage(""))
		assert.NoError(t, ValidateMessage("line one\r\nline two\t"))
		assert.NoError(t, ValidateMessage("Backup failed: Zürich\nRetry\tneeded"))
		assert.NoError(t, ValidateMessage(strings.Repeat("x", MaxMessageBytes)))
	})

	t.Run("byte limit", func(t *testing.T) {
		t.Parallel()

		assert.ErrorIs(t, ValidateMessage(strings.Repeat("x", MaxMessageBytes+1)), ErrMessageTooLarge)
	})

	t.Run("binary and control characters", func(t *testing.T) {
		t.Parallel()

		assert.ErrorIs(t, ValidateMessage("\xff"), ErrInvalidMessage)
		assert.ErrorIs(t, ValidateMessage("a\x00b"), ErrInvalidMessage)
		assert.ErrorIs(t, ValidateMessage("\x1b[31m"), ErrInvalidMessage)
	})

	t.Run("counts UTF-8 bytes rather than runes", func(t *testing.T) {
		t.Parallel()

		message := strings.Repeat("é", MaxMessageBytes/2)
		assert.NoError(t, ValidateMessage(message))
		assert.ErrorIs(t, ValidateMessage(message+"é"), ErrMessageTooLarge)
	})
}
