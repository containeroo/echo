package postgres

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
)

// TestPrepareWrites checks per-request authentication, grouping and fallback selection together.
func TestPrepareWrites(t *testing.T) {
	t.Parallel()
	secured := &pingState{
		standalone: true,
		digest:     security.Digest("valid"),
	}
	states := map[string]*pingState{
		"id":      secured,
		"alias":   secured,
		"running": {standalone: false},
		"missing": {standalone: true, alerting: true},
	}
	requests := []ingestion.Ping{
		{Address: "id", Token: "valid"},
		{Address: "alias", Token: "wrong"},
		{Address: "alias", Token: "valid"},
		{Address: "running"},
		{Address: "missing"},
		{Address: "running"},
	}
	batch := pingBatch{
		requests: requests,
		result:   ingestion.Result{Errors: make([]error, len(requests))},
	}

	candidates := batch.candidates(states)
	writes, err := batch.prepareWrites(candidates)
	require.NoError(t, err)

	assert.Equal(t, []int32{2}, writes.counts)
	assert.Equal(t, 2, writes.events)
	assert.Zero(t, batch.committed)
	assert.ErrorIs(t, batch.result.Errors[1], signal.ErrUnauthorized)
	assert.Equal(t, []bool{false, false, false, true, true, true}, batch.fallback)
	assert.Equal(t, ingestion.FallbackCounts{
		ingestion.FallbackExecution: 2,
		ingestion.FallbackLifecycle: 1,
	}, batch.fallbackReasons)
}
