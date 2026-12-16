package fixture

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRuntimePattern(t *testing.T) {
	t.Parallel()

	t.Run("stable", func(t *testing.T) {
		t.Parallel()
		for day := range 28 {
			assert.False(t, patternStable.slow(day))
		}
	})

	t.Run("degraded", func(t *testing.T) {
		t.Parallel()
		assert.True(t, patternDegraded.slow(0))
		assert.True(t, patternDegraded.slow(4))
		assert.False(t, patternDegraded.slow(5))
	})

	t.Run("recovered", func(t *testing.T) {
		t.Parallel()
		assert.False(t, patternRecovered.slow(2))
		assert.True(t, patternRecovered.slow(3))
		assert.True(t, patternRecovered.slow(7))
		assert.False(t, patternRecovered.slow(8))
	})

	t.Run("failed", func(t *testing.T) {
		t.Parallel()
		assert.False(t, patternFailed.slow(0))
	})
}
