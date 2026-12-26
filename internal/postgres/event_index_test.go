package postgres

import (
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
	m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
	r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: "webhook"})

	var method string
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT am.amname FROM pg_class c JOIN pg_am am ON am.oid = c.relam
WHERE c.oid = 'signal_events_retention_brin'::regclass
`).Scan(&method))
	require.Equal(t, "brin", method)

	cutoff := time.Now().UTC().Truncate(time.Microsecond).Add(-30 * 24 * time.Hour)
	old := cutoff.Add(-time.Hour)
	_, err := s.db.Exec(ctx, `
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
	step := s.eventHistoryStep(ctx, conn.Conn(), cutoff)
	more, err := step()
	require.NoError(t, err)
	require.True(t, more)
	status, err := s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	require.EqualValues(t, retentionBatchSize, status.PrunedPings)

	more, err = step()
	require.NoError(t, err)
	require.False(t, more)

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
	status, err = s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, total, status.PrunedPings)

	// The existing per-signal index and count retention must still work.
	count, _, err := pruneDetailedPingBatch(ctx, conn.Conn(), 1)
	require.NoError(t, err)
	assert.EqualValues(t, 2, count)
	var retained int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events WHERE signal_id = $1 AND kind = 'ping'`, m.ID).Scan(&retained))
	assert.Equal(t, 1, retained)
}

func TestBRINEventWindowSkipsLocksAndGaps(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Sparse history"))
	m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
	cutoff := time.Now().UTC().Truncate(time.Microsecond).Add(-30 * 24 * time.Hour)
	old := cutoff.Add(-time.Hour)

	// The first window contains a locked event and a recent ping. A large ID
	// gap separates both from a backdated event in the next window.
	_, err := s.db.Exec(ctx, `
INSERT INTO signal_events (id, signal_id, kind, occurred_at) OVERRIDING SYSTEM VALUE
VALUES (100, $1, 'ping', $2), (101, $1, 'ping', $3), ($4, $1, 'ping', $2)
`, m.ID, old, cutoff, 3*eventIDWindow)
	require.NoError(t, err)

	lock, err := s.db.Begin(ctx)
	require.NoError(t, err)
	defer lock.Rollback(ctx) //nolint:errcheck
	_, err = lock.Exec(ctx, "SELECT id FROM signal_events WHERE id = 100 FOR UPDATE")
	require.NoError(t, err)

	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()
	step := s.eventHistoryStep(ctx, conn.Conn(), cutoff)
	more, err := step()
	require.NoError(t, err)
	require.True(t, more)
	more, err = step()
	require.NoError(t, err)
	require.False(t, more)

	var ids []int64
	require.NoError(t, conn.QueryRow(ctx, "SELECT array_agg(id ORDER BY id) FROM signal_events WHERE kind = 'ping'").Scan(&ids))
	assert.Equal(t, []int64{100, 101}, ids)

	require.NoError(t, lock.Rollback(ctx))
	more, err = s.eventHistoryStep(ctx, conn.Conn(), cutoff)()
	require.NoError(t, err)
	require.False(t, more)
	status, err := s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 2, status.PrunedPings)
}
