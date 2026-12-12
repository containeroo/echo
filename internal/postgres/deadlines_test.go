package postgres

import (
	"log/slog"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIndexedScheduleDeadline(t *testing.T) {
	t.Parallel()

	t.Run("migration backfills existing schedules", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Schedules"))
		m := createSignal(t, s, ctx, signal.Record{
			Title:         "Backup",
			ExpectedEvery: time.Hour, GracePeriod: 5 * time.Minute,
		})
		waiting := createSignal(t, s, ctx, signal.Record{Title: "Waiting", ExpectedEvery: time.Hour})
		_, err := s.db.Exec(ctx, `
DROP TRIGGER signal_schedule_changed ON signals;
DROP TRIGGER run_schedule_changed ON signal_runs;
DROP FUNCTION wake_echo_signal_schedule();
DROP FUNCTION wake_echo_run_schedule();
CREATE TRIGGER signal_schedule_changed
AFTER INSERT OR UPDATE OR DELETE ON signals
FOR EACH ROW EXECUTE FUNCTION wake_echo_worker('echo_schedule');
CREATE TRIGGER run_schedule_changed
AFTER INSERT OR UPDATE OR DELETE ON signal_runs
FOR EACH ROW EXECUTE FUNCTION wake_echo_worker('echo_schedule');
ALTER TABLE signals DROP COLUMN schedule_deadline;
DELETE FROM echo_schema_migrations WHERE version IN (15, 16);
`)
		require.NoError(t, err)
		anchor := time.Now().Truncate(time.Microsecond)
		_, err = s.db.Exec(ctx, `UPDATE signals SET last_ping = $2 WHERE id = $1`, m.ID, anchor)
		require.NoError(t, err)
		require.NoError(t, s.Migrate(ctx, slog.Default()))
		require.NoError(t, s.Migrate(ctx, slog.Default()))

		var deadline *time.Time
		require.NoError(t, s.db.QueryRow(ctx, `SELECT schedule_deadline FROM signals WHERE id = $1`, waiting.ID).Scan(&deadline))
		assert.Nil(t, deadline)
		next, err := s.NextSignalDeadline(ctx)
		require.NoError(t, err)
		assert.True(t, next.Equal(anchor.Add(65*time.Minute)))
	})

	t.Run("generated deadline matches previous arithmetic across DST", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Schedules"))
		interval := createSignal(t, s, ctx, signal.Record{Title: "Interval", ExpectedEvery: 24 * time.Hour, GracePeriod: time.Hour})
		cron := createSignal(t, s, ctx, signal.Record{Title: "Cron", Cron: "0 2 * * *", Timezone: "Europe/Zurich", GracePeriod: time.Hour})
		createSignal(t, s, ctx, signal.Record{Title: "Waiting", ExpectedEvery: time.Hour})

		tx, err := s.db.Begin(ctx)
		require.NoError(t, err)
		defer tx.Rollback(ctx) //nolint:errcheck
		_, err = tx.Exec(ctx, `SET LOCAL TIME ZONE 'Europe/Zurich'`)
		require.NoError(t, err)
		// Cross the spring DST transition with an elapsed 24-hour interval.
		anchor := time.Date(2026, 3, 28, 12, 0, 0, 0, time.UTC)
		_, err = tx.Exec(ctx, `UPDATE signals SET armed_at = $2, last_ping = $2, schedule_anchor = $3 WHERE id = $1`, interval.ID, anchor.Add(-time.Hour), anchor)
		require.NoError(t, err)
		_, err = tx.Exec(ctx, `UPDATE signals SET armed_at = $2, cron_due = $3 WHERE id = $1`, cron.ID, anchor, anchor.Add(48*time.Hour))
		require.NoError(t, err)
		var matches bool
		require.NoError(t, tx.QueryRow(ctx, `
SELECT bool_and(schedule_deadline IS NOT DISTINCT FROM ((`+signalExpected+`) + (grace_period_ns::float8 / 1000) * interval '1 microsecond'))
FROM signals
`).Scan(&matches))
		assert.True(t, matches)
		var deadline time.Time
		require.NoError(t, tx.QueryRow(ctx, `SELECT schedule_deadline FROM signals WHERE id = $1`, interval.ID).Scan(&deadline))
		assert.True(t, deadline.Equal(anchor.Add(25*time.Hour)))
		require.NoError(t, tx.Commit(ctx))
	})

	t.Run("pings and pause changes maintain eligibility", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Schedules"))
		m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour, GracePeriod: time.Minute})
		next, err := s.NextSignalDeadline(ctx)
		require.NoError(t, err)
		assert.True(t, next.IsZero())
		require.NoError(t, s.Ping(ctx, m.ID, ""))
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		require.NotNil(t, state.NextExpected)
		next, err = s.NextSignalDeadline(ctx)
		require.NoError(t, err)
		assert.True(t, next.Equal(state.NextExpected.Add(time.Minute)))
		require.NoError(t, s.Fail(ctx, m.ID, ""))
		next, err = s.NextSignalDeadline(ctx)
		require.NoError(t, err)
		assert.True(t, next.IsZero())
		require.NoError(t, s.Ping(ctx, m.ID, ""))
		require.NoError(t, s.PauseSignal(ctx, m.ID, signal.PauseRequest{Mode: signal.PauseManual}))
		next, err = s.NextSignalDeadline(ctx)
		require.NoError(t, err)
		assert.True(t, next.IsZero())
		require.NoError(t, s.ResumeSignal(ctx, m.ID))
		next, err = s.NextSignalDeadline(ctx)
		require.NoError(t, err)
		assert.True(t, next.After(time.Now()))
	})
}

func TestIndexedDeadlineSelection(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Executions"))
	m := createSignal(t, s, ctx, signal.Record{
		Title:          "Overlapping deadlines",
		ExpectedEvery:  time.Hour,
		MaxRuntime:     30 * time.Minute,
		RuntimeWarning: 5 * time.Minute,
	})
	reportRun(t, s, ctx, m.ID, "", "start", runA)
	reportRun(t, s, ctx, m.ID, "", "start", runB)
	paused := createSignal(t, s, ctx, signal.Record{Title: "Paused execution", ExpectedEvery: time.Hour, MaxRuntime: time.Hour})
	reportRun(t, s, ctx, paused.ID, "", "start", runA)
	require.NoError(t, s.PauseSignal(ctx, paused.ID, signal.PauseRequest{Mode: signal.PauseManual}))
	warning := createSignal(t, s, ctx, signal.Record{Title: "Warning only", ExpectedEvery: time.Hour, RuntimeWarning: time.Minute})
	reportRun(t, s, ctx, warning.ID, "", "start", runA)
	createSignal(t, s, ctx, signal.Record{Title: "Waiting", ExpectedEvery: time.Hour})

	now := time.Now().Truncate(time.Microsecond)
	_, err := s.db.Exec(ctx, `UPDATE signals SET schedule_anchor = $2 WHERE id = $1`, m.ID, now.Add(-2*time.Hour))
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_runs SET started_at = $2, warning_deadline = $3, deadline = $4 WHERE signal_id = $1`, m.ID, now.Add(-2*time.Hour), now.Add(-90*time.Minute), now.Add(-30*time.Minute))
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_runs SET started_at = $2, deadline = $3 WHERE signal_id = $1`, paused.ID, now.Add(-4*time.Hour), now.Add(-3*time.Hour))
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_runs SET started_at = $2, warning_deadline = $3 WHERE signal_id = $1`, warning.ID, now.Add(-2*time.Minute), now.Add(-time.Minute))
	require.NoError(t, err)

	// The earlier paused runtime is excluded; multiple overdue entries for one signal are deduplicated.
	next, err := s.NextSignalDeadline(ctx)
	require.NoError(t, err)
	assert.True(t, next.Equal(now.Add(-90*time.Minute)))
	processed, err := s.MarkMissing(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, processed)
	state, err := s.Signal(ctx, m.ID)
	require.NoError(t, err)
	assert.Equal(t, signal.Missing, state.Status)
	assert.Zero(t, state.RunningCount)
	state, err = s.Signal(ctx, paused.ID)
	require.NoError(t, err)
	assert.Equal(t, signal.Paused, state.Status)
	state, err = s.Signal(ctx, warning.ID)
	require.NoError(t, err)
	assert.Equal(t, signal.Active, state.Status)
	assert.EqualValues(t, 1, state.SlowCount)
	processed, err = s.MarkMissing(ctx)
	require.NoError(t, err)
	assert.Zero(t, processed)
	next, err = s.NextSignalDeadline(ctx)
	require.NoError(t, err)
	assert.True(t, next.After(time.Now()))
}
