package postgres

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func signalIDMigrationSnapshot(t *testing.T, s *Store, ctx context.Context) string {
	t.Helper()
	var snapshot string
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT jsonb_build_array(
    (SELECT jsonb_agg(to_jsonb(s) ORDER BY id) FROM signals s),
    (SELECT jsonb_agg(to_jsonb(st) ORDER BY id) FROM signal_state st),
    (SELECT jsonb_agg(to_jsonb(e) ORDER BY id) FROM signal_events e),
    (SELECT jsonb_agg(to_jsonb(r) ORDER BY signal_id, receiver_id) FROM signal_receivers r),
    (SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM signal_runs r),
    (SELECT jsonb_agg(to_jsonb(p) ORDER BY id) FROM signal_pauses p)
)::text
`).Scan(&snapshot))
	return snapshot
}

func TestNativeSignalAddressResolution(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Address resolution"))
	a := createSignal(t, s, ctx, signal.Record{Title: "A", ExpectedEvery: time.Hour, PingAlias: "backup-a"})
	b := createSignal(t, s, ctx, signal.Record{Title: "B", ExpectedEvery: time.Hour})
	c := createSignal(t, s, ctx, signal.Record{Title: "C", ExpectedEvery: time.Hour})
	assert.ErrorIs(t, s.Ping(ctx, "not-a-uuid", ""), signal.ErrUnknown)
	assert.ErrorIs(t, s.Ping(ctx, strings.ReplaceAll(a.ID, "-", ""), ""), signal.ErrUnknown)
	result := s.processPingBatch(ctx, []ingestion.Ping{
		{Address: a.PingAlias},
		{Address: b.ID},
		{Address: "not-a-uuid"},
		{Address: strings.ReplaceAll(c.ID, "-", "")},
	})
	require.Len(t, result.Errors, 4)
	require.NoError(t, result.Errors[0])
	require.NoError(t, result.Errors[1])
	assert.ErrorIs(t, result.Errors[2], signal.ErrUnknown)
	assert.ErrorIs(t, result.Errors[3], signal.ErrUnknown)
	assert.Equal(t, 2, result.Committed)
	assert.Zero(t, result.Fallback)
	_, err := s.Signal(ctx, "not-a-uuid")
	assert.ErrorIs(t, err, signal.ErrUnknown)
	_, err = s.Availability(ctx, "not-a-uuid")
	assert.ErrorIs(t, err, signal.ErrUnknown)
	_, err = s.ExecutionHistory(ctx, "not-a-uuid", "24h")
	assert.ErrorIs(t, err, signal.ErrUnknown)
	assert.ErrorIs(t, s.DeleteSignal(ctx, "not-a-uuid"), signal.ErrUnknown)
	assertBatchHistory(t, s, ctx, a.ID, 1)
	assertBatchHistory(t, s, ctx, b.ID, 1)
	assertBatchHistory(t, s, ctx, c.ID, 0)
}
