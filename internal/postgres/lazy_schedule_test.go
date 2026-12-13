package postgres

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// readScheduleCheck reads the indexed check and the exact failure deadline together.
func readScheduleCheck(t *testing.T, s *Store, ctx context.Context, id string) (*time.Time, *time.Time) {
	t.Helper()
	var check, deadline *time.Time
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT next_check_at, schedule_deadline
FROM signal_state WHERE id = $1
`, id).Scan(&check, &deadline))
	return check, deadline
}

func TestLazyScheduleChecks(t *testing.T) {
	t.Parallel()

	t.Run("ordinary reports leave the indexed check unchanged", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Ordinary reports"))
		m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour, GracePeriod: time.Minute})
		check, deadline := readScheduleCheck(t, s, ctx, m.ID)
		assert.Nil(t, check)
		assert.Nil(t, deadline)
		anchor := time.Now().Add(-10 * time.Minute).Truncate(time.Microsecond)
		_, err := s.db.Exec(ctx, `UPDATE signal_state SET last_ping = $2 WHERE id = $1`, m.ID, anchor)
		require.NoError(t, err)
		check, deadline = readScheduleCheck(t, s, ctx, m.ID)
		require.NotNil(t, check)
		require.NotNil(t, deadline)
		assert.True(t, check.Equal(anchor.Add(61*time.Minute)))
		assert.True(t, check.Equal(*deadline))

		require.NoError(t, s.Ping(ctx, m.ID, ""))
		result := s.processPingBatch(ctx, []ingestion.Ping{{Address: m.ID}})
		require.Equal(t, 1, result.Committed)
		require.Len(t, result.Errors, 1)
		require.NoError(t, result.Errors[0])
		next, exact := readScheduleCheck(t, s, ctx, m.ID)
		require.NotNil(t, next)
		require.NotNil(t, exact)
		assert.True(t, next.Equal(*check))
		assert.True(t, exact.After(*deadline))
		assertBatchHistory(t, s, ctx, m.ID, 2)
	})

	t.Run("stale checks are refreshed without recording an outage", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Early checks"))
		m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
		require.NoError(t, s.Ping(ctx, m.ID, ""))
		old := time.Now().Add(-time.Minute).Truncate(time.Microsecond)
		_, err := s.db.Exec(ctx, `UPDATE signal_state SET next_check_at = $2 WHERE id = $1`, m.ID, old)
		require.NoError(t, err)
		next, err := s.NextSignalDeadline(ctx)
		require.NoError(t, err)
		assert.True(t, next.Equal(old))
		assert.Zero(t, readOperationalSnapshot(t, s, ctx).SchedulerLagSeconds)

		processed, err := s.MarkMissing(ctx)
		require.NoError(t, err)
		assert.Equal(t, 1, processed)
		check, exact := readScheduleCheck(t, s, ctx, m.ID)
		require.NotNil(t, check)
		require.NotNil(t, exact)
		assert.True(t, check.Equal(*exact))
		assert.True(t, check.After(time.Now()))
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Active, state.Status)
		assert.Equal(t, []string{"ping"}, failureEventKinds(t, s, ctx, m.ID))
		processed, err = s.MarkMissing(ctx)
		require.NoError(t, err)
		assert.Zero(t, processed)
	})

	t.Run("real outage uses the exact deadline rather than the stale check", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Overdue checks"))
		m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour, GracePeriod: time.Minute})
		anchor := time.Now().Add(-2 * time.Hour).Truncate(time.Microsecond)
		_, err := s.db.Exec(ctx, `UPDATE signal_state SET last_ping = $2, next_check_at = $3 WHERE id = $1`, m.ID, anchor, anchor)
		require.NoError(t, err)
		check, exact := readScheduleCheck(t, s, ctx, m.ID)
		require.NotNil(t, check)
		require.NotNil(t, exact)
		assert.True(t, check.Before(*exact))
		assert.InDelta(t, time.Since(*exact).Seconds(), readOperationalSnapshot(t, s, ctx).SchedulerLagSeconds, 2)
		processed, err := s.MarkMissing(ctx)
		require.NoError(t, err)
		assert.Equal(t, 1, processed)
		var missingAt time.Time
		require.NoError(t, s.db.QueryRow(ctx, `SELECT occurred_at FROM signal_events WHERE signal_id = $1 AND kind = 'missing'`, m.ID).Scan(&missingAt))
		assert.True(t, missingAt.Equal(*exact))
		check, _ = readScheduleCheck(t, s, ctx, m.ID)
		assert.Nil(t, check)
		assert.Zero(t, readOperationalSnapshot(t, s, ctx).SchedulerLagSeconds)
		processed, err = s.MarkMissing(ctx)
		require.NoError(t, err)
		assert.Zero(t, processed)
	})

	t.Run("late ping still records missing and restored before scheduler runs", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Late ping"))
		m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
		_, err := s.db.Exec(ctx, `UPDATE signal_state SET last_ping = now() - interval '2 hours' WHERE id = $1`, m.ID)
		require.NoError(t, err)
		result := s.processPingBatch(ctx, []ingestion.Ping{{Address: m.ID}})
		assert.Zero(t, result.Committed)
		assert.Equal(t, 1, result.Fallback)
		require.Len(t, result.Errors, 1)
		require.NoError(t, result.Errors[0])
		assert.Equal(t, []string{"missing", "restored"}, failureEventKinds(t, s, ctx, m.ID))
		check, exact := readScheduleCheck(t, s, ctx, m.ID)
		require.NotNil(t, check)
		require.NotNil(t, exact)
		assert.False(t, check.After(*exact))
		// A retained early check is harmless even if recovery occurred before the scheduler woke.
		_, err = s.MarkMissing(ctx)
		require.NoError(t, err)
		assert.Equal(t, []string{"missing", "restored"}, failureEventKinds(t, s, ctx, m.ID))
	})
}

func TestLazyScheduleCheckLifecycle(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Cron checks"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Cron", Cron: "0 * * * *", Timezone: "UTC", GracePeriod: time.Minute})
	anchor := time.Now().Truncate(time.Microsecond)
	const setCron = `UPDATE signal_state SET armed_at = $2, cron_due = $3 WHERE id = $1`
	_, err := s.db.Exec(ctx, setCron, m.ID, anchor, anchor.Add(time.Hour))
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, setCron, m.ID, anchor, anchor.Add(2*time.Hour))
	require.NoError(t, err)
	check, exact := readScheduleCheck(t, s, ctx, m.ID)
	require.NotNil(t, check)
	require.NotNil(t, exact)
	assert.True(t, check.Equal(anchor.Add(61*time.Minute)))
	assert.True(t, exact.Equal(anchor.Add(121*time.Minute)))
	_, err = s.db.Exec(ctx, setCron, m.ID, anchor, anchor.Add(30*time.Minute))
	require.NoError(t, err)
	check, exact = readScheduleCheck(t, s, ctx, m.ID)
	require.NotNil(t, check)
	require.NotNil(t, exact)
	assert.True(t, check.Equal(*exact))
	assert.True(t, check.Equal(anchor.Add(31*time.Minute)))

	_, err = s.db.Exec(ctx, `UPDATE signals SET grace_period_ns = 0 WHERE id = $1`, m.ID)
	require.NoError(t, err)
	check, exact = readScheduleCheck(t, s, ctx, m.ID)
	require.NotNil(t, check)
	require.NotNil(t, exact)
	assert.True(t, check.Equal(*exact))
	assert.True(t, check.Equal(anchor.Add(30*time.Minute)))

	// A caller cannot move an indexed check beyond the exact failure deadline.
	_, err = s.db.Exec(ctx, `UPDATE signal_state SET next_check_at = $2 WHERE id = $1`, m.ID, anchor.Add(24*time.Hour))
	require.NoError(t, err)
	check, exact = readScheduleCheck(t, s, ctx, m.ID)
	require.NotNil(t, check)
	require.NotNil(t, exact)
	assert.True(t, check.Equal(*exact))

	require.NoError(t, s.PauseSignal(ctx, m.ID, signal.PauseRequest{Mode: signal.PauseTimed, Duration: time.Hour}))
	check, _ = readScheduleCheck(t, s, ctx, m.ID)
	assert.Nil(t, check)
	require.NoError(t, s.ResumeSignal(ctx, m.ID))
	check, exact = readScheduleCheck(t, s, ctx, m.ID)
	require.NotNil(t, check)
	require.NotNil(t, exact)
	assert.True(t, check.Equal(*exact))
	require.NoError(t, s.Fail(ctx, m.ID, ""))
	check, _ = readScheduleCheck(t, s, ctx, m.ID)
	assert.Nil(t, check)
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	check, exact = readScheduleCheck(t, s, ctx, m.ID)
	require.NotNil(t, check)
	require.NotNil(t, exact)
	assert.True(t, check.Equal(*exact))
}

func TestLazyScheduleCheckMigration(t *testing.T) {
	t.Parallel()
	s := testStoreWithMigrations(t, migrationsThrough(t, 20))
	ctx := scoped(t, "admin", createGroup(t, s, "Migration"))
	const activeID = "00000000-0000-4000-8000-000000000001"
	const waitingID = "00000000-0000-4000-8000-000000000002"
	const pausedID = "00000000-0000-4000-8000-000000000003"
	const missingID = "00000000-0000-4000-8000-000000000004"
	_, err := s.db.Exec(ctx, `
INSERT INTO signals (id, group_id, title, slug, expected_every_ns)
VALUES ($1, $5, 'Active', 'active', 3600000000000),
       ($2, $5, 'Waiting', 'waiting', 3600000000000),
       ($3, $5, 'Paused', 'paused', 3600000000000),
       ($4, $5, 'Missing', 'missing', 3600000000000)
`, activeID, waitingID, pausedID, missingID, group.FromContext(ctx).GroupID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_state SET armed_at = now() WHERE id IN ($1, $2, $3)`, activeID, pausedID, missingID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_state SET pause_mode = 'manual', paused_at = now() WHERE id = $1`, pausedID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_state SET alerting = true, missing_since = now() WHERE id = $1`, missingID)
	require.NoError(t, err)
	var before, after int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events`).Scan(&before))
	require.NoError(t, s.migrate(ctx, slog.Default(), migrationsThrough(t, 21)))
	require.NoError(t, s.migrate(ctx, slog.Default(), migrationsThrough(t, 21)))
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events`).Scan(&after))
	assert.Equal(t, before, after)
	check, exact := readScheduleCheck(t, s, ctx, activeID)
	require.NotNil(t, check)
	require.NotNil(t, exact)
	assert.True(t, check.Equal(*exact))
	for _, id := range []string{waitingID, pausedID, missingID} {
		check, _ := readScheduleCheck(t, s, ctx, id)
		assert.Nil(t, check)
	}
	var indexExists, oldIndexGone bool
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT to_regclass('signal_state_next_check') IS NOT NULL,
       to_regclass('signal_state_schedule_deadline') IS NULL
`).Scan(&indexExists, &oldIndexGone))
	assert.True(t, indexExists)
	assert.True(t, oldIndexGone)
}
