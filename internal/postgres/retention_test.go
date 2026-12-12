package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHistoryRetentionBatches(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Batched retention"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	const total = 2*retentionBatchSize + 3
	// Equal timestamps force the cursor to use the identity column, not just the timestamp.
	_, err := s.db.Exec(ctx, `
INSERT INTO signal_events (signal_id, kind, occurred_at)
SELECT $1, 'ping', now() - interval '31 days' FROM generate_series(1, $2::integer)
`, m.ID, total)
	require.NoError(t, err)

	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()
	cutoff := time.Now().Add(-maintenance.Retention)
	count, cursor, err := pruneHistoryBatch(ctx, conn.Conn(), cutoff, pruneEventsSQL, countPrunedEventsSQL, retentionCursor{})
	require.NoError(t, err)
	require.EqualValues(t, retentionBatchSize, count)
	status, err := s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, retentionBatchSize, status.Events)

	count, cursor, err = pruneHistoryBatch(ctx, conn.Conn(), cutoff, pruneEventsSQL, countPrunedEventsSQL, cursor)
	require.NoError(t, err)
	require.EqualValues(t, retentionBatchSize, count)
	count, cursor, err = pruneHistoryBatch(ctx, conn.Conn(), cutoff, pruneEventsSQL, countPrunedEventsSQL, cursor)
	require.NoError(t, err)
	require.EqualValues(t, 3, count)
	count, _, err = pruneHistoryBatch(ctx, conn.Conn(), cutoff, pruneEventsSQL, countPrunedEventsSQL, cursor)
	require.NoError(t, err)
	assert.Zero(t, count)
	status, err = s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, total, status.Events)
	var remaining int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events WHERE signal_id = $1 AND occurred_at < $2`, m.ID, cutoff).Scan(&remaining))
	assert.Zero(t, remaining)
}

func TestRetentionPreservesActiveHistory(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Active history"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	_, err := s.db.Exec(ctx, `
UPDATE signals SET history_since = now() - interval '40 days' WHERE id = $1
`, m.ID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
INSERT INTO signal_runs (signal_id, started_at, finished_at, outcome)
VALUES ($1, NULL, now() - interval '31 days', 'success'),
       ($1, NULL, now() - interval '1 day', 'success'),
       ($1, now() - interval '40 days', NULL, 'running')
`, m.ID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
INSERT INTO signal_pauses (signal_id, started_at, ended_at)
VALUES ($1, now() - interval '40 days', now() - interval '31 days'),
       ($1, now() - interval '32 days', now() - interval '1 day'),
       ($1, now() - interval '1 hour', NULL)
`, m.ID)
	require.NoError(t, err)
	require.NoError(t, s.RunMaintenance(ctx, true))

	var runs, active, pauses, open int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*), count(*) FILTER (WHERE outcome = 'running') FROM signal_runs WHERE signal_id = $1
`, m.ID).Scan(&runs, &active))
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*), count(*) FILTER (WHERE ended_at IS NULL) FROM signal_pauses WHERE signal_id = $1
`, m.ID).Scan(&pauses, &open))
	assert.Equal(t, 2, runs)
	assert.Equal(t, 1, active)
	assert.Equal(t, 2, pauses)
	assert.Equal(t, 1, open)

	var since time.Time
	require.NoError(t, s.db.QueryRow(ctx, `SELECT history_since FROM signals WHERE id = $1`, m.ID).Scan(&since))
	assert.WithinDuration(t, time.Now().Add(-maintenance.Retention), since, time.Minute)
	status, err := s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	assert.Equal(t, maintenance.Completed, status.State)
}

func TestPingHistoryCountLimit(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Ping history limit"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	_, err := s.db.Exec(ctx, `
INSERT INTO signal_events (signal_id, kind, occurred_at)
SELECT $1, 'ping', now() FROM generate_series(1, 1010)
`, m.ID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
INSERT INTO signal_events (signal_id, kind, occurred_at) VALUES ($1, 'failure', now())
`, m.ID)
	require.NoError(t, err)
	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()
	require.NoError(t, prunePingHistory(ctx, conn.Conn(), 5))
	var pings, failures int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*) FILTER (WHERE kind = 'ping'), count(*) FILTER (WHERE kind = 'failure')
FROM signal_events WHERE signal_id = $1
`, m.ID).Scan(&pings, &failures))
	assert.Equal(t, 5, pings)
	assert.Equal(t, 1, failures)
}

func TestMaintenancePingHistoryLimit(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Ping limit policy"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	_, err := s.db.Exec(ctx, `
INSERT INTO signal_events (signal_id, kind, occurred_at)
SELECT $1, 'ping', now() FROM generate_series(1, 1005)
`, m.ID)
	require.NoError(t, err)
	s.maintenancePolicy.PingHistoryLimit = 0
	require.NoError(t, s.RunMaintenance(ctx, true))
	var count int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events WHERE signal_id = $1 AND kind = 'ping'`, m.ID).Scan(&count))
	assert.Equal(t, 1005, count)
	s.maintenancePolicy.PingHistoryLimit = maintenance.DefaultPingHistoryLimit
	require.NoError(t, s.RunMaintenance(ctx, true))
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events WHERE signal_id = $1 AND kind = 'ping'`, m.ID).Scan(&count))
	assert.Equal(t, 1000, count)
}
