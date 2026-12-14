package postgres

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

func TestDeadlineBatches(t *testing.T) {
	t.Parallel()
	t.Run("default", func(t *testing.T) {
		t.Parallel()
		testDeadlineBatches(t, signal.DefaultSchedulerBatchSize)
	})
	t.Run("configured", func(t *testing.T) {
		t.Parallel()
		testDeadlineBatches(t, 100)
	})
	t.Run("maximum", func(t *testing.T) {
		t.Parallel()
		testDeadlineBatches(t, signal.MaxSchedulerBatchSize)
	})
}

func TestSetSchedulerBatchSize(t *testing.T) {
	t.Parallel()
	s := &Store{schedulerBatchSize: signal.DefaultSchedulerBatchSize}
	require.Error(t, s.SetSchedulerBatchSize(0))
	require.Error(t, s.SetSchedulerBatchSize(signal.MaxSchedulerBatchSize+1))
	assert.Equal(t, signal.DefaultSchedulerBatchSize, s.schedulerBatchSize)
	require.NoError(t, s.SetSchedulerBatchSize(1))
	assert.Equal(t, 1, s.schedulerBatchSize)
}

// testDeadlineBatches verifies exact bounded commits and eventual completion.
func testDeadlineBatches(t *testing.T, size int) {
	t.Helper()
	s := testStore(t)
	require.Equal(t, signal.DefaultSchedulerBatchSize, s.schedulerBatchSize)
	require.NoError(t, s.SetSchedulerBatchSize(size))
	groupID := createGroup(t, s, "Outage")
	ctx := scoped(t, "admin", groupID)
	total := 2*size + 3
	_, err := s.db.Exec(ctx, `
INSERT INTO signals (group_id, title, slug, expected_every_ns)
SELECT $1, 'Outage ' || n, 'outage-' || n, 3600000000000
FROM generate_series(1, $2::integer) n
`, groupID, total)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
UPDATE signal_state SET last_ping = now() - interval '2 hours'
WHERE id IN (SELECT id FROM signals WHERE group_id = $1)
`, groupID)
	require.NoError(t, err)

	var committed int
	for _, want := range []int{size, size, 3, 0} {
		processed, err := s.MarkMissing(ctx)
		require.NoError(t, err)
		require.Equal(t, want, processed)
		committed += want
		var missing int
		require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signals JOIN signal_state USING (id) WHERE group_id = $1 AND alerting`, groupID).Scan(&missing))
		assert.Equal(t, committed, missing)
		if want == size {
			next, err := s.NextSignalDeadline(ctx)
			require.NoError(t, err)
			assert.False(t, next.IsZero())
			assert.True(t, next.Before(time.Now()))
		}
	}

	var missing, events, distinctSignals int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signals JOIN signal_state USING (id) WHERE group_id = $1 AND alerting`, groupID).Scan(&missing))
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*), count(DISTINCT e.signal_id)
FROM signal_events e JOIN signals s ON s.id = e.signal_id
WHERE s.group_id = $1 AND e.kind = 'missing'
`, groupID).Scan(&events, &distinctSignals))
	assert.Equal(t, total, missing)
	assert.Equal(t, total, events)
	assert.Equal(t, total, distinctSignals)
	next, err := s.NextSignalDeadline(ctx)
	require.NoError(t, err)
	assert.True(t, next.IsZero())
}

// TestSchedulerDuringInFlightPing measures unrelated overdue work while a ping holds its signal lock.
func TestSchedulerDuringInFlightPing(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := t.Context()
	groupID := createGroup(t, s, "Concurrent outage")
	_, err := s.db.Exec(ctx, `
INSERT INTO signals (group_id, title, slug, expected_every_ns)
SELECT $1, 'Outage ' || n, 'outage-' || n, 3600000000000
FROM generate_series(1, 20) n`, groupID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
UPDATE signal_state SET last_ping = now() - interval '2 hours'
WHERE id IN (SELECT id FROM signals WHERE group_id = $1)
`, groupID)
	require.NoError(t, err)
	var busy string
	require.NoError(t, s.db.QueryRow(ctx, "SELECT id FROM signals WHERE group_id=$1 ORDER BY id LIMIT 1", groupID).Scan(&busy))

	// Hold a real ping transaction just before commit so the scheduler still sees its old deadline.
	tx, err := s.db.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(ctx) // nolint:errcheck
	state, err := loadReportState(ctx, tx, busy, true)
	require.NoError(t, err)
	require.NoError(t, applyRunReport(ctx, tx, &state, protocol.RunReport{Action: protocol.RunSuccess}, time.Now().Truncate(time.Microsecond)))
	pid := int64(tx.Conn().PgConn().PID())
	done := make(chan error, 1)
	start := time.Now()
	go func() { _, err := s.MarkMissing(ctx); done <- err }()
	require.Eventually(t, func() bool {
		var waiting bool
		err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE $1::integer = ANY(pg_blocking_pids(pid)))`, pid).Scan(&waiting)
		return err == nil && waiting
	}, 5*time.Second, 10*time.Millisecond)

	var missing int
	require.NoError(t, s.db.QueryRow(ctx, "SELECT count(*) FROM signals JOIN signal_state USING (id) WHERE group_id=$1 AND alerting", groupID).Scan(&missing))
	t.Logf("%d unrelated signals committed missing while the ping held the lock", missing)
	require.NoError(t, tx.Commit(ctx))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("scheduler did not drain after ping commit")
	}
	require.NoError(t, s.db.QueryRow(ctx, "SELECT count(*) FROM signals JOIN signal_state USING (id) WHERE group_id=$1 AND alerting AND id<>$2", groupID, busy).Scan(&missing))
	require.Equal(t, 19, missing)
	// The ping postponed its exact deadline while the scheduler waited for its lock.
	// The consumed early check must advance, rather than scheduling the same row forever.
	check, exact := readScheduleCheck(t, s, ctx, busy)
	require.NotNil(t, check)
	require.NotNil(t, exact)
	assert.True(t, check.Equal(*exact))
	assert.True(t, check.After(time.Now()))
	processed, err := s.MarkMissing(ctx)
	require.NoError(t, err)
	assert.Zero(t, processed)
	t.Logf("all unrelated deadlines committed after %s including the controlled lock hold", time.Since(start))
}
