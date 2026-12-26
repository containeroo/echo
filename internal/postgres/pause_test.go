package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSignalPause(t *testing.T) {
	t.Parallel()

	t.Run("manual pause records reports without generating alerts", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Manual pause"))
		r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: signal.ReceiverWebhook})
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Receivers:     []string{r.ID},
		})
		require.NoError(t, s.Fail(ctx, m.ID, ""))
		require.NoError(t, s.PauseSignal(ctx, m.ID, signal.PauseRequest{Mode: signal.PauseManual}))
		require.NoError(t, s.Fail(ctx, m.ID, ""))
		require.NoError(t, s.Ping(ctx, m.ID, ""))
		requireMarkMissing(t, s, ctx)
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Paused, state.Status)
		assert.Nil(t, state.NextExpected)
		require.NotNil(t, state.LastPing)
		next, err := s.NextSignalDeadline(ctx)
		require.NoError(t, err)
		assert.True(t, next.IsZero())
		result, err := signal.DeliverNext(ctx, s, func(_ context.Context, _ signal.Receiver, _ signal.Event) error {
			t.Fatal("paused signal has queued notifications")
			return nil
		})
		require.NoError(t, err)
		assert.False(t, result.Attempted)
		require.NoError(t, s.ResumeSignal(ctx, m.ID))
		state, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Active, state.Status)
		require.NotNil(t, state.NextExpected)
		assert.WithinDuration(t, time.Now().Add(time.Hour), *state.NextExpected, time.Second)
		assert.Equal(t, []string{"missing", "ping"}, failureEventKinds(t, s, ctx, m.ID))
	})

	t.Run("next ping requires authentication and a new report", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Ping pause"))
		token, err := security.Generate()
		require.NoError(t, err)
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Secure:        true,
			PingTokenHash: security.Digest(token),
		})
		reportRun(t, s, ctx, m.ID, token, "0", runA)
		require.NoError(t, s.PauseSignal(ctx, m.ID, signal.PauseRequest{Mode: signal.PauseUntilPing}))
		require.ErrorIs(t, s.Ping(ctx, m.ID, ""), signal.ErrUnauthorized)
		reportRun(t, s, ctx, m.ID, token, "0", runA)
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Paused, state.Status)
		reportRun(t, s, ctx, m.ID, token, "start", runB)
		state, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Active, state.Status)
		assert.Equal(t, int64(1), state.RunningCount)
	})

	t.Run("timed expiry resumes from the persisted deadline", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Timed pause"))
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:            "Backup",
			ExpectedEvery:    time.Hour,
			StartImmediately: true,
		})
		require.NoError(t, s.PauseSignal(ctx, m.ID, signal.PauseRequest{Mode: signal.PauseTimed, Duration: time.Hour}))
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		require.NotNil(t, state.PauseUntil)
		next, err := s.NextSignalDeadline(ctx)
		require.NoError(t, err)
		assert.True(t, next.Equal(*state.PauseUntil))
		until := time.Now().Add(-time.Minute).Truncate(time.Microsecond)
		start := until.Add(-time.Hour)
		_, err = s.db.Exec(ctx, `UPDATE signal_state SET paused_at = $2, pause_until = $3 WHERE id = $1`, m.ID, start, until)
		require.NoError(t, err)
		_, err = s.db.Exec(ctx, `UPDATE signal_pauses SET started_at = $2 WHERE signal_id = $1`, m.ID, start)
		require.NoError(t, err)
		requireMarkMissing(t, s, ctx)
		state, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Active, state.Status)
		require.NotNil(t, state.NextExpected)
		assert.True(t, state.NextExpected.Equal(until.Add(time.Hour)))
	})

	t.Run("runtime deadlines are extended by the suspended interval", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Runtime pause"))
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Limits:        signal.ExecutionLimits{MaxRuntime: time.Hour},
		})
		reportRun(t, s, ctx, m.ID, "", "start", runA)
		require.NoError(t, s.PauseSignal(ctx, m.ID, signal.PauseRequest{Mode: signal.PauseManual}))
		started := time.Now().Add(-2 * time.Hour).Truncate(time.Microsecond)
		deadline := started.Add(time.Hour)
		paused := started.Add(time.Minute)
		_, err := s.db.Exec(ctx, `UPDATE signal_runs SET started_at = $2, deadline = $3 WHERE signal_id = $1`, m.ID, started, deadline)
		require.NoError(t, err)
		_, err = s.db.Exec(ctx, `UPDATE signal_state SET paused_at = $2 WHERE id = $1`, m.ID, paused)
		require.NoError(t, err)
		_, err = s.db.Exec(ctx, `UPDATE signal_pauses SET started_at = $2 WHERE signal_id = $1`, m.ID, paused)
		require.NoError(t, err)
		requireMarkMissing(t, s, ctx)
		require.NoError(t, s.ResumeSignal(ctx, m.ID))
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		assert.Equal(t, signal.RunRunning, history.Runs[0].Outcome)
		require.NotNil(t, history.Runs[0].Deadline)
		assert.WithinDuration(t, time.Now().Add(59*time.Minute), *history.Runs[0].Deadline, time.Second)
	})

	t.Run("waiting signals stay waiting and viewers cannot suspend monitoring", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		id := createGroup(t, s, "Permissions")
		ctx := scoped(t, "admin", id)
		m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
		require.NoError(t, s.CreateLocalUser(ctx, "viewer", "hash"))
		require.NoError(t, s.SetMembership(ctx, "admin", id, "viewer", group.Viewer))
		viewer := scoped(t, "viewer", id)
		request := signal.PauseRequest{Mode: signal.PauseManual}
		require.ErrorIs(t, s.PauseSignal(viewer, m.ID, request), group.ErrForbidden)
		require.NoError(t, s.PauseSignal(ctx, m.ID, request))
		require.ErrorIs(t, s.ResumeSignal(viewer, m.ID), group.ErrForbidden)
		require.NoError(t, s.ResumeSignal(ctx, m.ID))
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Waiting, state.Status)
	})

	t.Run("availability excludes paused periods", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Coverage"))
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:            "Backup",
			ExpectedEvery:    24 * time.Hour,
			StartImmediately: true,
		})
		_, err := s.db.Exec(ctx, `UPDATE signal_state SET history_since = now() - interval '2 hours', armed_at = now() - interval '2 hours' WHERE id = $1`, m.ID)
		require.NoError(t, err)
		_, err = s.db.Exec(ctx, `INSERT INTO signal_pauses (signal_id, started_at, ended_at) VALUES ($1, now() - interval '90 minutes', now() - interval '30 minutes')`, m.ID)
		require.NoError(t, err)
		a, err := s.Availability(ctx, m.ID)
		require.NoError(t, err)
		assert.True(t, a.Measured())
		assert.Equal(t, float64(100), a.Percent)
		require.NotEmpty(t, a.Days)
		last := a.Days[len(a.Days)-1]
		require.NotNil(t, last.CoveredSeconds)
		assert.InDelta(t, 3600, *last.CoveredSeconds, 2)
	})
}
