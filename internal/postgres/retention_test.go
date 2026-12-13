package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5/pgconn"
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
UPDATE signal_state SET history_since = now() - interval '40 days' WHERE id = $1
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
	require.NoError(t, s.RequestMaintenance(ctx))
	require.NoError(t, s.RunMaintenance(ctx))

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
	require.NoError(t, s.db.QueryRow(ctx, `SELECT history_floor FROM maintenance_status WHERE singleton`).Scan(&since))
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
	var deleted bool
	step := s.pingHistoryStep(ctx, conn.Conn(), 5, &deleted)
	for {
		more, err := step()
		require.NoError(t, err)
		if !more {
			break
		}
	}
	var pings, failures int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*) FILTER (WHERE kind = 'ping'), count(*) FILTER (WHERE kind = 'failure')
FROM signal_events WHERE signal_id = $1
`, m.ID).Scan(&pings, &failures))
	assert.True(t, deleted)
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
	require.NoError(t, s.RequestMaintenance(ctx))
	require.NoError(t, s.RunMaintenance(ctx))
	var count int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events WHERE signal_id = $1 AND kind = 'ping'`, m.ID).Scan(&count))
	assert.Equal(t, 1005, count)
	s.maintenancePolicy.PingHistoryLimit = maintenance.DefaultPingHistoryLimit
	require.NoError(t, s.RequestMaintenance(ctx))
	require.NoError(t, s.RunMaintenance(ctx))
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events WHERE signal_id = $1 AND kind = 'ping'`, m.ID).Scan(&count))
	assert.Equal(t, 1000, count)
}

func TestRetentionSkipsLockedRowsDuringIngestion(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Cooperative retention")), 15*time.Second)
	defer cancel()
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	_, err := s.db.Exec(ctx, `
INSERT INTO signal_events (signal_id, kind, occurred_at)
SELECT $1, 'ping', now() - interval '31 days' FROM generate_series(1, 2)
`, m.ID)
	require.NoError(t, err)
	tx, err := s.db.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(ctx) // nolint:errcheck
	var locked int64
	require.NoError(t, tx.QueryRow(ctx, `
SELECT id FROM signal_events WHERE signal_id = $1 AND kind = 'ping'
ORDER BY occurred_at, id LIMIT 1 FOR UPDATE
`, m.ID).Scan(&locked))
	require.NoError(t, s.RequestMaintenance(ctx))
	done := make(chan error, 1)
	go func() { done <- s.RunMaintenance(ctx) }()
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	var kept bool
	require.NoError(t, s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM signal_events WHERE id = $1)`, locked).Scan(&kept))
	assert.True(t, kept)
	status, err := s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 1, status.PrunedPings)
	require.NoError(t, tx.Commit(ctx))
	require.NoError(t, s.RequestMaintenance(ctx))
	require.NoError(t, s.RunMaintenance(ctx))
	status, err = s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 2, status.PrunedPings)
	var pings int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events WHERE signal_id = $1 AND kind = 'ping'`, m.ID).Scan(&pings))
	assert.Equal(t, 2, pings)
}

func TestRetentionBudgetVisitsEveryCategory(t *testing.T) {
	t.Parallel()
	var visits []int
	var general, pings retentionWork
	steps := []retentionStep{
		general.track(func() (bool, error) { visits = append(visits, 1); return true, nil }),
		general.track(func() (bool, error) { visits = append(visits, 2); return true, nil }),
		pings.track(func() (bool, error) { visits = append(visits, 3); return false, nil }),
	}
	require.NoError(t, runRetentionSteps(t.Context(), steps, time.Now().Add(-time.Second)))
	assert.Equal(t, 2, general.remaining)
	assert.Zero(t, pings.remaining)
	assert.Equal(t, []int{1, 2, 3}, visits)
}

func TestRetentionDeferredCategory(t *testing.T) {
	t.Parallel()

	var general, pings retentionWork
	steps := []retentionStep{
		general.track(func() (bool, error) { return false, nil }),
		pings.track(func() (bool, error) { return false, &pgconn.PgError{Code: "55P03"} }),
	}
	require.NoError(t, runRetentionSteps(t.Context(), steps, time.Now().Add(time.Second)))
	assert.Zero(t, general.remaining)
	assert.Equal(t, 1, pings.remaining)
}

func TestPingRetentionBatchBound(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Bounded ping pruning"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	const keep = 10
	const total = pingRetentionBatchSize + keep + 1
	_, err := s.db.Exec(ctx, `
INSERT INTO signal_events (signal_id, kind, occurred_at)
SELECT $1, 'ping', now() FROM generate_series(1, $2::integer)
`, m.ID, total)
	require.NoError(t, err)
	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()
	count, end, err := prunePingHistoryBatch(ctx, conn.Conn(), keep)
	require.NoError(t, err)
	assert.False(t, end)
	assert.EqualValues(t, pingRetentionBatchSize, count)
	status, err := s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, count, status.PrunedPings)
	var retained int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events WHERE signal_id = $1 AND kind = 'ping'`, m.ID).Scan(&retained))
	assert.Equal(t, keep+1, retained)
}

func TestPingRetentionPreservesSnapshottedNotification(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Cron retention"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", Schedule: signal.Schedule{Cron: "0 * * * *", Timezone: "UTC"}})
	r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: "webhook"})
	_, err := s.db.Exec(ctx, `
INSERT INTO signal_events (signal_id, kind, occurred_at)
VALUES ($1, 'ping', '2026-01-01 00:01:00+00'),
       ($1, 'missing', '2026-01-01 00:02:00+00'),
       ($1, 'ping', '2026-01-01 00:03:00+00'),
       ($1, 'ping', '2026-01-01 00:04:00+00')
`, m.ID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
WITH snapshot AS (
    UPDATE signal_events
    SET schedule_every_ns = 0, schedule_grace_ns = 0,
        schedule_cron = '0 * * * *', schedule_timezone = 'UTC',
        last_ping_at = '2026-01-01 00:01:00+00'
    WHERE signal_id = $1 AND kind = 'missing'
    RETURNING id
)
INSERT INTO deliveries (event_id, receiver_id)
SELECT id, $2 FROM snapshot
`, m.ID, r.ID)
	require.NoError(t, err)
	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()
	count, _, err := prunePingHistoryBatch(ctx, conn.Conn(), 1)
	require.NoError(t, err)
	assert.EqualValues(t, 2, count)
	var old, newest int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*) FILTER (WHERE occurred_at < '2026-01-01 00:02:00+00'),
       count(*) FILTER (WHERE occurred_at > '2026-01-01 00:03:00+00')
FROM signal_events WHERE signal_id = $1 AND kind = 'ping'
`, m.ID).Scan(&old, &newest))
	assert.Zero(t, old)
	assert.Equal(t, 1, newest)
	var lastPing time.Time
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT e.last_ping_at FROM deliveries d JOIN signal_events e ON e.id = d.event_id
WHERE e.signal_id = $1
`, m.ID).Scan(&lastPing))
	assert.True(t, lastPing.Equal(time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)))
}

func TestPingRetentionRollsBackWithProgress(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Rollback retention"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	_, err := s.db.Exec(ctx, `
INSERT INTO signal_events (signal_id, kind, occurred_at)
SELECT $1, 'ping', now() FROM generate_series(1, 10)
`, m.ID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `ALTER TABLE maintenance_status ADD CHECK (pruned_ping_events = 0)`)
	require.NoError(t, err)
	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()
	count, _, err := prunePingHistoryBatch(ctx, conn.Conn(), 1)
	require.Error(t, err)
	assert.Zero(t, count)
	var retained int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events WHERE signal_id = $1 AND kind = 'ping'`, m.ID).Scan(&retained))
	assert.Equal(t, 10, retained)
}
