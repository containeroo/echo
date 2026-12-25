package config

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestValidateRound(t *testing.T) {
	t.Parallel()
	t.Run("valid", func(t *testing.T) { t.Parallel(); require.NoError(t, validateRound("1/6")) })
	t.Run("missing separator", func(t *testing.T) { t.Parallel(); require.ErrorIs(t, validateRound("1"), errInvalidRound) })
	t.Run("invalid current", func(t *testing.T) { t.Parallel(); require.ErrorIs(t, validateRound("x/6"), errInvalidRound) })
	t.Run("invalid total", func(t *testing.T) { t.Parallel(); require.ErrorIs(t, validateRound("1/x"), errInvalidRound) })
	t.Run("zero", func(t *testing.T) { t.Parallel(); require.ErrorIs(t, validateRound("0/6"), errInvalidRound) })
	t.Run("oversized", func(t *testing.T) { t.Parallel(); require.ErrorIs(t, validateRound("1/1000001"), errInvalidRound) })
	t.Run("current exceeds total", func(t *testing.T) {
		t.Parallel()
		require.ErrorContains(t, validateRound("7/6"), "current must not exceed total")
	})
}
