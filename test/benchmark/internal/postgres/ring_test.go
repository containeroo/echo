package postgres

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDecodeRingSnapshot(t *testing.T) {
	t.Parallel()
	t.Run("overwrites do not count as background deletions", func(t *testing.T) {
		t.Parallel()
		counts, err := decodeRingSnapshot("500 26 526 0 0 0")
		require.NoError(t, err)
		require.EqualValues(t, 526, counts.Total())
		require.EqualValues(t, 26, counts.Overwritten)
		require.Zero(t, counts.Pruned)
		require.Zero(t, *counts.Excess)
	})
	t.Run("bad slot despite matching total", func(t *testing.T) {
		t.Parallel()
		_, err := decodeRingSnapshot("500 26 526 1 0 0")
		require.ErrorContains(t, err, "1 invalid signals")
	})
	t.Run("unexpected background delete", func(t *testing.T) {
		t.Parallel()
		_, err := decodeRingSnapshot("499 26 526 0 1 0")
		require.ErrorContains(t, err, "1 deleted")
	})
	t.Run("unaccounted sequence", func(t *testing.T) {
		t.Parallel()
		_, err := decodeRingSnapshot("500 25 526 0 0 0")
		require.ErrorContains(t, err, "526 issued")
	})
}
