package postgres

import (
	"os"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBRINEventAgeRetention(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "BRIN history"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: "webhook"})

	// Use the actual experimental DDL in this disposable schema.
	ddl, err := os.ReadFile("../../test/benchmark/sql/event-age-brin.sql")
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, string(ddl))
	require.NoError(t, err)

	cutoff := time.Now().UTC().Truncate(time.Microsecond).Add(-30 * 24 * time.Hour)
	old := cutoff.Add(-time.Hour)
	_, err = s.db.Exec(ctx, `
INSERT INTO signal_events (signal_id, kind, occurred_at)
VALUES ($1, 'ping', $2), ($1, 'ping', $2), ($1, 'ping', $3)
`, m.ID, cutoff.Add(time.Hour), cutoff)
	require.NoError(t, err)

	// Backdated inserts and identical timestamps must not be skipped by the age cursor.
	const total = retentionBatchSize + 3
	_, err = s.db.Exec(ctx, `
INSERT INTO signal_events (signal_id, kind, occurred_at)
SELECT $1, 'ping', $2 FROM generate_series(1, $3::integer)
`, m.ID, old, total)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
WITH queued AS (
    INSERT INTO signal_events (signal_id, kind, occurred_at)
    VALUES ($1, 'missing', $2) RETURNING id
)
INSERT INTO deliveries (event_id, receiver_id)
SELECT id, $3 FROM queued
`, m.ID, old, r.ID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
WITH finished AS (
    INSERT INTO signal_events (signal_id, kind, occurred_at)
    VALUES ($1, 'restored', $2) RETURNING id
)
INSERT INTO notification_deliveries (event_id, receiver_id, receiver_name, receiver_kind, status, finished_at)
SELECT id, $3, 'Ops', 'webhook', 'delivered', now() FROM finished
`, m.ID, old, r.ID)
	require.NoError(t, err)

	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()
	count, cursor, err := pruneHistoryBatch(ctx, conn.Conn(), cutoff, pruneEventsSQL, countPrunedEventsSQL, retentionCursor{})
	require.NoError(t, err)
	require.EqualValues(t, retentionBatchSize, count)
	count, cursor, err = pruneHistoryBatch(ctx, conn.Conn(), cutoff, pruneEventsSQL, countPrunedEventsSQL, cursor)
	require.NoError(t, err)
	require.EqualValues(t, 3, count)
	count, _, err = pruneHistoryBatch(ctx, conn.Conn(), cutoff, pruneEventsSQL, countPrunedEventsSQL, cursor)
	require.NoError(t, err)
	assert.Zero(t, count)

	var expired, recent, protected int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*) FILTER (WHERE kind = 'ping' AND occurred_at < $2),
       count(*) FILTER (WHERE kind = 'ping' AND occurred_at >= $2),
       count(*) FILTER (WHERE kind IN ('missing', 'restored'))
FROM signal_events WHERE signal_id = $1
`, m.ID, cutoff).Scan(&expired, &recent, &protected))
	assert.Zero(t, expired)
	assert.Equal(t, 3, recent)
	assert.Equal(t, 2, protected)
	status, err := s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, total, status.PrunedPings)

	// The existing per-signal index and count retention must still work.
	count, _, err = prunePingHistoryBatch(ctx, conn.Conn(), 1)
	require.NoError(t, err)
	assert.EqualValues(t, 2, count)
	var retained int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events WHERE signal_id = $1 AND kind = 'ping'`, m.ID).Scan(&retained))
	assert.Equal(t, 1, retained)
}
