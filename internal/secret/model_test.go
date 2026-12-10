package secret

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidate(t *testing.T) {
	t.Parallel()

	t.Run("file source rejects absolute paths and traversal", func(t *testing.T) {
		t.Parallel()

		validationErr := Validate(Input{
			Name:   "token",
			Source: File,
			Value:  "/etc/passwd",
		})
		require.ErrorIs(t, validationErr, ErrInvalid)

		validationErr2 := Validate(Input{
			Name:   "token",
			Source: File,
			Value:  "../token",
		})
		require.ErrorIs(t, validationErr2, ErrInvalid)

		validationErr3 := Validate(Input{
			Name:   "token",
			Source: File,
			Value:  "${HOME}",
		})
		require.ErrorIs(t, validationErr3, ErrInvalid)
	})

	t.Run("accepts encrypted values at the byte limit", func(t *testing.T) {
		t.Parallel()

		input := Input{
			Name:   "token",
			Source: Encrypted,
			Value:  strings.Repeat("x", MaxValueSize),
		}
		require.NoError(t, Validate(input))
		input.Value += "x"
		assert.ErrorIs(t, Validate(input), ErrInvalid)
	})

	t.Run("rejects blank encrypted values", func(t *testing.T) {
		t.Parallel()

		assert.ErrorIs(t, Validate(Input{
			Name:   "token",
			Source: Encrypted,
			Value:  " \t\n",
		}), ErrInvalid)
	})

	t.Run("requires dedicated environment bindings", func(t *testing.T) {
		t.Parallel()

		input := Input{
			Name:   "token",
			Source: Environment,
			Value:  "ECHO_SECRET_TOKEN_1",
		}
		require.NoError(t, Validate(input))
		input.Value = "ECHO_SECRET_"
		assert.ErrorIs(t, Validate(input), ErrInvalid)
		input.Value = "ECHO_SECRET_lowercase"
		assert.ErrorIs(t, Validate(input), ErrInvalid)
		input.Value = "HOME"
		assert.ErrorIs(t, Validate(input), ErrInvalid)
	})

	t.Run("accepts a mounted filename and rejects hidden files", func(t *testing.T) {
		t.Parallel()

		input := Input{
			Name:   "token",
			Source: File,
			Value:  "slack-token.txt",
		}
		require.NoError(t, Validate(input))
		input.Value = ".token"
		assert.ErrorIs(t, Validate(input), ErrInvalid)
		input.Value = strings.Repeat("a", maxFileNameLength+1)
		assert.ErrorIs(t, Validate(input), ErrInvalid)
	})

	t.Run("rejects unknown provider", func(t *testing.T) {
		t.Parallel()

		assert.ErrorIs(t, Validate(Input{
			Name:   "token",
			Source: "unknown",
			Value:  "value",
		}), ErrInvalid)
	})
}

func TestValidName(t *testing.T) {
	t.Parallel()

	t.Run("accepts lowercase names at the length limit", func(t *testing.T) {
		t.Parallel()

		assert.True(t, ValidName("slack-token_1"))
		assert.True(t, ValidName(strings.Repeat("a", maxNameLength)))
		assert.False(t, ValidName(strings.Repeat("a", maxNameLength+1)))
	})

	t.Run("rejects empty and non-reference names", func(t *testing.T) {
		t.Parallel()

		assert.False(t, ValidName(""))
		assert.False(t, ValidName("Token"))
		assert.False(t, ValidName("a/b"))
		assert.False(t, ValidName("${token}"))
	})
}
