package stack

import (
	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestReplicaPlan(t *testing.T) {
	t.Parallel()
	t.Run("split", func(t *testing.T) {
		t.Parallel()
		h := New(config.Harness{Layout: config.LayoutSplit, Replicas: 3, Profile: config.ProfileOff}, t.TempDir())
		plan := h.replicaPlan()
		require.Len(t, plan, 3)
		assert.True(t, plan[0].acceptsLoad())
		assert.False(t, plan[1].acceptsLoad())
		assert.False(t, plan[2].acceptsLoad())
		assert.False(t, plan[0].profile)
		assert.Equal(t, 3, plan[2].number)
	})
	t.Run("combined", func(t *testing.T) {
		t.Parallel()
		h := New(config.Harness{Layout: config.LayoutCombined, Replicas: 2, Profile: config.ProfileOff}, t.TempDir())
		plan := h.replicaPlan()
		require.Len(t, plan, 2)
		assert.True(t, plan[0].acceptsLoad())
		assert.True(t, plan[1].acceptsLoad())
	})
}
