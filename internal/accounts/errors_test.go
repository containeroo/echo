package accounts

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountOperationError(t *testing.T) {
	t.Parallel()

	t.Run("translates duplicate username", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, accountOperationError(ErrUsernameTaken), ErrUsernameTaken)
	})

	t.Run("translates missing administrator", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, accountOperationError(ErrNotFound), ErrAccountUnavailable)
	})

	t.Run("preserves unrelated failures", func(t *testing.T) {
		t.Parallel()

		other := errors.New("storage unavailable")

		require.ErrorIs(t, accountOperationError(other), other)
	})
}
