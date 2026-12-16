package protocol

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestMode(t *testing.T) {
	t.Parallel()

	t.Run("CPU", func(t *testing.T) {
		t.Parallel()
		assert.True(t, ModeCPU.Valid())
		assert.True(t, ModeCPU.ValidDuration(time.Second))
	})

	t.Run("Allocs", func(t *testing.T) {
		t.Parallel()
		assert.True(t, ModeAllocs.Valid())
		assert.True(t, ModeAllocs.ValidDuration(time.Second))
	})

	t.Run("Heap", func(t *testing.T) {
		t.Parallel()
		assert.True(t, ModeHeap.Valid())
		assert.True(t, ModeHeap.ValidDuration(time.Second))
	})

	t.Run("Mutex", func(t *testing.T) {
		t.Parallel()
		assert.True(t, ModeMutex.Valid())
		assert.True(t, ModeMutex.ValidDuration(time.Second))
	})

	t.Run("Block", func(t *testing.T) {
		t.Parallel()
		assert.True(t, ModeBlock.Valid())
		assert.True(t, ModeBlock.ValidDuration(time.Second))
	})

	t.Run("Trace", func(t *testing.T) {
		t.Parallel()
		assert.True(t, ModeTrace.Valid())
		assert.True(t, ModeTrace.ValidDuration(time.Second))
	})

	t.Run("zero", func(t *testing.T) {
		t.Parallel()
		assert.False(t, ModeCPU.ValidDuration(0))
	})

	t.Run("fractional seconds", func(t *testing.T) {
		t.Parallel()
		assert.False(t, ModeCPU.ValidDuration(1500*time.Millisecond))
	})

	t.Run("CPU above limit", func(t *testing.T) {
		t.Parallel()
		assert.False(t, ModeCPU.ValidDuration(MaxDuration+time.Second))
	})

	t.Run("trace above limit", func(t *testing.T) {
		t.Parallel()
		assert.False(t, ModeTrace.ValidDuration(MaxTraceDuration+time.Second))
	})

	t.Run("CPU limit", func(t *testing.T) {
		t.Parallel()
		assert.True(t, ModeCPU.ValidDuration(MaxDuration))
	})

	t.Run("trace limit", func(t *testing.T) {
		t.Parallel()
		assert.True(t, ModeTrace.ValidDuration(MaxTraceDuration))
	})

	t.Run("unknown mode", func(t *testing.T) {
		t.Parallel()
		assert.False(t, Mode("unknown").Valid())
	})
}
