package docker

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEmptyCommand(t *testing.T) {
	t.Parallel()

	t.Run("run rejects empty arguments", func(t *testing.T) {
		t.Parallel()

		err := Run(t.Context(), nil, nil, io.Discard, io.Discard)
		require.ErrorContains(t, err, "missing Docker command")
	})

	t.Run("output rejects empty arguments", func(t *testing.T) {
		t.Parallel()

		output, err := Output(t.Context())
		require.ErrorContains(t, err, "missing Docker command")
		assert.Empty(t, output)
	})
}

func TestWait(t *testing.T) {
	t.Parallel()

	t.Run("returns after successful probe", func(t *testing.T) {
		t.Parallel()

		var calls int

		err := Wait(t.Context(), time.Millisecond, func(context.Context) bool {
			calls++
			return calls == 2
		})
		require.NoError(t, err)
		assert.Equal(t, 2, calls)
	})

	t.Run("cancellation prevents further probes", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var calls int

		err := Wait(ctx, time.Hour, func(context.Context) bool {
			calls++
			cancel()
			return false
		})
		require.ErrorIs(t, err, context.Canceled)
		assert.Equal(t, 1, calls)
	})
}
