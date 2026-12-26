package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIndexedScheduleDeadline(t *testing.T) {
	t.Parallel()

	t.Run("generated deadline matches previous arithmetic across DST", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Schedules"))
		interval := createSignal(t, s, ctx, signal.SaveRequest{Title: "Interval", ExpectedEvery: 24 * time.Hour, GracePeriod: time.Hour})
		cron := createSignal(t, s, ctx, signal.SaveRequest{Title: "Cron", Cron: "0 2 * * *", Timezone: "Europe/Zurich", GracePeriod: time.Hour})
		createSignal(t, s, ctx, signal.SaveRequest{Title: "Waiting", ExpectedEvery: time.Hour})

		tx, err := s.db.Begin(ctx)
		require.NoError(t, err)
		defer tx.Rollback(ctx) //nolint:errcheck
		_, err = tx.Exec(ctx, `SET LOCAL TIME ZONE 'Europe/Zurich'`)
		require.NoError(t, err)
		// Cross the spring DST transition with an elapsed 24-hour interval.
		anchor := time.Date(2026, 3, 28, 12, 0, 0, 0, time.UTC)
		_, err = tx.Exec(ctx, `UPDATE signal_state SET armed_at = $2, last_ping = $2, schedule_anchor = $3 WHERE id = $1`, interval.ID, anchor.Add(-time.Hour), anchor)
		require.NoError(t, err)
		_, err = tx.Exec(ctx, `UPDATE signal_state SET armed_at = $2, cron_due = $3 WHERE id = $1`, cron.ID, anchor, anchor.Add(48*time.Hour))
		require.NoError(t, err)
		var matches bool
		require.NoError(t, tx.QueryRow(ctx, `
SELECT bool_and(schedule_deadline IS NOT DISTINCT FROM ((`+signalExpected+`) + (grace_period_ns::float8 / 1000) * interval '1 microsecond'))
FROM signals JOIN signal_state USING (id)
`).Scan(&matches))
		assert.True(t, matches)
		var deadline, check time.Time
		require.NoError(t, tx.QueryRow(ctx, `SELECT schedule_deadline, next_check_at FROM signal_state WHERE id = $1`, interval.ID).Scan(&deadline, &check))
		assert.True(t, deadline.Equal(anchor.Add(25*time.Hour)))
		assert.True(t, check.Equal(deadline))
		require.NoError(t, tx.QueryRow(ctx, `SELECT schedule_deadline, next_check_at FROM signal_state WHERE id = $1`, cron.ID).Scan(&deadline, &check))
		assert.True(t, deadline.Equal(anchor.Add(49*time.Hour)))
		assert.True(t, check.Equal(deadline))
		require.NoError(t, tx.Commit(ctx))
	})

	t.Run("pings and pause changes maintain eligibility", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Schedules"))
		m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour, GracePeriod: time.Minute})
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
	m := createSignal(t, s, ctx, signal.SaveRequest{
		Title:         "Overlapping deadlines",
		ExpectedEvery: time.Hour,
		Limits: signal.ExecutionLimits{
			MaxRuntime:     30 * time.Minute,
			RuntimeWarning: 5 * time.Minute,
		},
	})
	reportRun(t, s, ctx, m.ID, "", "start", runA)
	reportRun(t, s, ctx, m.ID, "", "start", runB)
	paused := createSignal(t, s, ctx, signal.SaveRequest{Title: "Paused execution", ExpectedEvery: time.Hour, Limits: signal.ExecutionLimits{MaxRuntime: time.Hour}})
	reportRun(t, s, ctx, paused.ID, "", "start", runA)
	require.NoError(t, s.PauseSignal(ctx, paused.ID, signal.PauseRequest{Mode: signal.PauseManual}))
	warning := createSignal(t, s, ctx, signal.SaveRequest{Title: "Warning only", ExpectedEvery: time.Hour, Limits: signal.ExecutionLimits{RuntimeWarning: time.Minute}})
	reportRun(t, s, ctx, warning.ID, "", "start", runA)
	createSignal(t, s, ctx, signal.SaveRequest{Title: "Waiting", ExpectedEvery: time.Hour})
	ordinary := createSignal(t, s, ctx, signal.SaveRequest{Title: "Ordinary overdue", ExpectedEvery: time.Hour})
	healthy := createSignal(t, s, ctx, signal.SaveRequest{Title: "Healthy stale check", ExpectedEvery: time.Hour})
	require.NoError(t, s.Ping(ctx, healthy.ID, ""))
	timed := createSignal(t, s, ctx, signal.SaveRequest{
		Title:            "Timed pause",
		ExpectedEvery:    time.Hour,
		StartImmediately: true,
	})
	require.NoError(t, s.PauseSignal(ctx, timed.ID, signal.PauseRequest{Mode: signal.PauseTimed, Duration: time.Hour}))

	now := time.Now().Truncate(time.Microsecond)
	_, err := s.db.Exec(ctx, `UPDATE signal_state SET schedule_anchor = $2 WHERE id = $1`, m.ID, now.Add(-2*time.Hour))
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_runs SET started_at = $2, warning_deadline = $3, deadline = $4 WHERE signal_id = $1`, m.ID, now.Add(-2*time.Hour), now.Add(-90*time.Minute), now.Add(-30*time.Minute))
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_runs SET started_at = $2, deadline = $3 WHERE signal_id = $1`, paused.ID, now.Add(-4*time.Hour), now.Add(-3*time.Hour))
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_runs SET started_at = $2, warning_deadline = $3 WHERE signal_id = $1`, warning.ID, now.Add(-2*time.Minute), now.Add(-time.Minute))
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_state SET last_ping = $2 WHERE id = $1`, ordinary.ID, now.Add(-2*time.Hour))
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_state SET next_check_at = $2 WHERE id = $1`, healthy.ID, now.Add(-time.Minute))
	require.NoError(t, err)

	until := now.Add(-time.Minute)
	start := until.Add(-time.Hour)
	_, err = s.db.Exec(ctx, `UPDATE signal_state SET paused_at = $2, pause_until = $3 WHERE id = $1`, timed.ID, start, until)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_pauses SET started_at = $2 WHERE signal_id = $1`, timed.ID, start)
	require.NoError(t, err)

	// The earlier paused runtime is excluded; multiple overdue entries for one signal are deduplicated.
	next, err := s.NextSignalDeadline(ctx)
	require.NoError(t, err)
	assert.True(t, next.Equal(now.Add(-90*time.Minute)))
	processed, err := s.MarkMissing(ctx)
	require.NoError(t, err)
	assert.Equal(t, 5, processed)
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
	assert.Equal(t, []string{"missing"}, failureEventKinds(t, s, ctx, ordinary.ID))
	assert.Equal(t, []string{"ping"}, failureEventKinds(t, s, ctx, healthy.ID))
	check, exact := readScheduleCheck(t, s, ctx, healthy.ID)
	require.NotNil(t, check)
	require.NotNil(t, exact)
	assert.True(t, check.Equal(*exact))
	state, err = s.Signal(ctx, timed.ID)
	require.NoError(t, err)
	assert.Equal(t, signal.Active, state.Status)
	require.NotNil(t, state.NextExpected)
	assert.True(t, state.NextExpected.Equal(until.Add(time.Hour)))
	processed, err = s.MarkMissing(ctx)
	require.NoError(t, err)
	assert.Zero(t, processed)
	next, err = s.NextSignalDeadline(ctx)
	require.NoError(t, err)
	assert.True(t, next.After(time.Now()))
}
