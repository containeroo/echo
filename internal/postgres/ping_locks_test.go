package postgres

import (
	"crypto/sha256"
	"fmt"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/ingestion"
)

func TestRepeatedPingTarget(t *testing.T) {
	t.Parallel()
	a := ingestion.Ping{Address: "first"}
	b := ingestion.Ping{Address: "second"}
	assert.False(t, samePingTarget([]ingestion.Ping{a}))
	assert.False(t, samePingTarget([]ingestion.Ping{a, a, b}))
	assert.True(t, samePingTarget([]ingestion.Ping{a, {Address: a.Address, Token: "different"}}))
}

// BenchmarkPingLockTargets measures lock preparation independently of PostgreSQL latency.
func BenchmarkPingLockTargets(b *testing.B) {
	b.Run("same-uuid", func(b *testing.B) { benchmarkPingLocks(b, 1) })
	b.Run("alternating", func(b *testing.B) { benchmarkPingLocks(b, 2) })
	b.Run("distinct", func(b *testing.B) { benchmarkPingLocks(b, 32) })
	b.Run("same-alias", func(b *testing.B) { benchmarkPingLocks(b, 0) })
}

// benchmarkPingLocks prepares a 32-request batch with the specified number of distinct IDs.
func benchmarkPingLocks(b *testing.B, distinct int) {
	requests := make([]ingestion.Ping, 32)
	for i := range requests {
		if distinct == 0 {
			requests[i].Address = "nightly"
			continue
		}
		digest := sha256.Sum256([]byte{byte(i % distinct)})
		requests[i].Address = uuid.UUID(digest[:16]).String()
	}
	b.ReportAllocs()
	for b.Loop() {
		_, _, err := pingLockTargets(requests)
		if err != nil {
			b.Fatal(err)
		}
	}
}

// TestPingLockTargets checks that only SQL lock inputs are deduplicated.
func TestPingLockTargets(t *testing.T) {
	t.Parallel()
	const id = "abcdef01-2345-6789-abcd-ef0123456789"
	const upper = "ABCDEF01-2345-6789-ABCD-EF0123456789"
	t.Run("mixed addresses and credentials", func(t *testing.T) {
		t.Parallel()
		requests := []ingestion.Ping{
			{Address: id, Token: "first"},
			{Address: "nightly"},
			{Address: id, Token: "second"},
			{Address: upper},
			{Address: "nightly"},
		}
		ids, aliases, err := pingLockTargets(requests)
		require.NoError(t, err)
		require.Len(t, ids, 1)
		assert.Equal(t, id, ids[0].String())
		assert.Equal(t, []string{"nightly", upper}, aliases)
		assert.Equal(t, "second", requests[2].Token)
	})
	t.Run("one repeated alias", func(t *testing.T) {
		t.Parallel()
		ids, aliases, err := pingLockTargets([]ingestion.Ping{{Address: "backup"}, {Address: "backup"}})
		require.NoError(t, err)
		assert.Empty(t, ids)
		assert.Equal(t, []string{"backup"}, aliases)
	})
	t.Run("full batch of distinct targets", func(t *testing.T) {
		t.Parallel()
		requests := make([]ingestion.Ping, ingestion.MaxBatchSize)
		for i := range requests {
			requests[i].Address = fmt.Sprintf("alias-%d", i)
		}
		_, aliases, err := pingLockTargets(requests)
		require.NoError(t, err)
		assert.Len(t, aliases, len(requests))
	})
	t.Run("oversized batch", func(t *testing.T) {
		t.Parallel()
		_, _, err := pingLockTargets(make([]ingestion.Ping, ingestion.MaxBatchSize+1))
		require.Error(t, err)
	})
}

// TestPingTargetCollision verifies that a collision preserves distinct addresses and detects repeats.
func TestPingTargetCollision(t *testing.T) {
	t.Parallel()
	requests := []ingestion.Ping{
		{Address: "other"},
		{Address: "nightly"},
		{Address: "nightly"},
	}

	// Force a collision at the initial slot regardless of the randomized seed.
	var seen pingTargetSet
	seen[pingTargetSlot("nightly")] = 1
	assert.False(t, seen.duplicate(requests, 1))
	assert.True(t, seen.duplicate(requests, 2))
}
