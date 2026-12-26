package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSignalStateSeparation(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "State separation"))
	m := signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour, GracePeriod: time.Minute}
	id, err := s.SaveSignal(ctx, m)
	require.NoError(t, err)
	m.ID = id

	configBefore, stateBefore := signalTupleVersions(t, s, ctx, id)
	require.NoError(t, s.Ping(ctx, id, ""))
	result := s.processPingBatch(ctx, []ingestion.Ping{{Address: id}})
	require.Equal(t, 1, result.Committed)
	require.Len(t, result.Errors, 1)
	require.NoError(t, result.Errors[0])
	configAfter, stateAfter := signalTupleVersions(t, s, ctx, id)
	assert.Equal(t, configBefore, configAfter, "reports must not create configuration tuple versions")
	assert.NotEqual(t, stateBefore, stateAfter)
	assertBatchHistory(t, s, ctx, id, 2)

	m.Title = "Renamed"
	_, err = s.SaveSignal(ctx, m)
	require.NoError(t, err)
	configRenamed, stateRenamed := signalTupleVersions(t, s, ctx, id)
	assert.NotEqual(t, configAfter, configRenamed)
	assert.Equal(t, stateAfter, stateRenamed, "a title change must not rewrite runtime state")

	m.ExpectedEvery = 30 * time.Minute
	m.GracePeriod = 2 * time.Minute
	_, err = s.SaveSignal(ctx, m)
	require.NoError(t, err)
	var interval, grace int64
	var deadline, lastPing time.Time
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT schedule_every_ns, schedule_grace_ns, schedule_deadline, last_ping
FROM signal_state WHERE id = $1
`, id).Scan(&interval, &grace, &deadline, &lastPing))
	assert.Equal(t, m.ExpectedEvery.Nanoseconds(), interval)
	assert.Equal(t, m.GracePeriod.Nanoseconds(), grace)
	assert.True(t, deadline.Equal(lastPing.Add(32*time.Minute)))

	// The reverse FK rejects independent removal of a required state row.
	_, err = s.db.Exec(ctx, `DELETE FROM signal_state WHERE id = $1`, id)
	require.Error(t, err)
	require.NoError(t, s.DeleteSignal(ctx, id))
	var count int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_state WHERE id = $1`, id).Scan(&count))
	assert.Zero(t, count)
}

// signalTupleVersions observes row versions without relying on delayed statistics collection.
func signalTupleVersions(t *testing.T, s *Store, ctx context.Context, id string) (string, string) {
	t.Helper()
	var configuration, state string
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT s.xmin::text || ':' || s.ctid::text, st.xmin::text || ':' || st.ctid::text
FROM signals s JOIN signal_state st ON st.id = s.id
WHERE s.id = $1
`, id).Scan(&configuration, &state))
	return configuration, state
}

func TestPingBatchReadsStateAfterLock(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "State visibility")), 20*time.Second)
	defer cancel()
	m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	tx, err := s.db.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	state, err := loadReportState(ctx, tx, m.ID, false)
	require.NoError(t, err)
	require.NoError(t, reportFailure(ctx, tx, &state, time.Now().Truncate(time.Microsecond), ""))
	var pid int32
	require.NoError(t, tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid))
	results := make(chan ingestion.Result, 1)
	go func() { results <- s.processPingBatch(ctx, []ingestion.Ping{{Address: m.ID}}) }()
	require.Eventually(t, func() bool {
		var blocked bool
		err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked)
		return err == nil && blocked
	}, 5*time.Second, 20*time.Millisecond)
	require.NoError(t, tx.Commit(ctx))
	select {
	case result := <-results:
		assert.Zero(t, result.Committed)
		assert.Equal(t, 1, result.Fallback)
		require.Len(t, result.Errors, 1)
		require.NoError(t, result.Errors[0])
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	assert.Equal(t, []string{"ping", "missing", "restored"}, failureEventKinds(t, s, ctx, m.ID))
}
