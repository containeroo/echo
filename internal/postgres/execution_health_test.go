package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

func TestExecutionDeadline(t *testing.T) {
	t.Parallel()

	t.Run("disabled limit is nil", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, executionDeadline(time.Now(), 0))
	})

	t.Run("enabled limit is relative to start", func(t *testing.T) {
		t.Parallel()
		now := time.Now()
		require.Equal(t, now.Add(time.Minute), *executionDeadline(now, time.Minute))
	})
}

func TestWarnSlowRuns(t *testing.T) {
	t.Parallel()

	t.Run("one warning is delivered without marking the signal missing", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Slow runs"))
		receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: signal.ReceiverWebhook})
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Limits: signal.ExecutionLimits{
				RuntimeWarning: time.Minute,
				MaxRuntime:     10 * time.Minute,
			},
			Receivers: []string{receiver.ID},
		})
		reportRun(t, s, ctx, m.ID, "", "start", runA)
		_, err := s.db.Exec(ctx, `UPDATE signal_runs SET started_at = now() - interval '2 minutes', warning_deadline = now() - interval '1 minute' WHERE signal_id = $1`, m.ID)
		require.NoError(t, err)
		next, err := s.NextSignalDeadline(ctx)
		require.NoError(t, err)
		assert.True(t, next.Before(time.Now()))
		requireMarkMissing(t, s, ctx)
		requireMarkMissing(t, s, ctx)

		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Active, state.Status)
		assert.EqualValues(t, 1, state.SlowCount)
		assert.Nil(t, state.LastPing)
		var kinds []signal.EventKind
		for {
			result, err := signal.DeliverNext(ctx, s, func(_ context.Context, _ signal.Receiver, event signal.Event) error {
				kinds = append(kinds, event.Kind)
				return nil
			})
			require.NoError(t, err)
			if !result.Attempted {
				break
			}
		}
		assert.Equal(t, []signal.EventKind{signal.EventRuntimeWarning}, kinds)
		reportRun(t, s, ctx, m.ID, "", "0", runA)
		state, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Active, state.Status)
		assert.Zero(t, state.SlowCount)
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		assert.Equal(t, signal.RunSucceeded, history.Runs[0].Outcome)
		assert.NotNil(t, history.Runs[0].WarnedAt)
	})

	t.Run("overdue hard deadline suppresses stale warning", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Overdue"))
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Limits: signal.ExecutionLimits{
				RuntimeWarning: time.Minute,
				MaxRuntime:     2 * time.Minute,
			},
		})
		reportRun(t, s, ctx, m.ID, "", "start", runA)
		_, err := s.db.Exec(ctx, `UPDATE signal_runs SET started_at = now() - interval '3 minutes', warning_deadline = now() - interval '2 minutes', deadline = now() - interval '1 minute' WHERE signal_id = $1`, m.ID)
		require.NoError(t, err)
		requireMarkMissing(t, s, ctx)
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		assert.Equal(t, signal.RunTimedOut, history.Runs[0].Outcome)
		assert.Nil(t, history.Runs[0].WarnedAt)
	})
}

func TestUpdateRunProgress(t *testing.T) {
	t.Parallel()

	t.Run("heartbeat cannot conceal stalled progress or renew the schedule", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Progress"))
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Limits: signal.ExecutionLimits{
				HeartbeatTimeout: 5 * time.Minute,
				ProgressTimeout:  10 * time.Minute,
			},
		})
		reportRun(t, s, ctx, m.ID, "", "start", runA)
		before, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		require.NotNil(t, before.NextExpected)
		progress := protocol.RunReport{ID: runA, Action: protocol.RunProgress, ProgressMessage: "Uploading"}
		require.NoError(t, s.ReportExecution(ctx, m.ID, "", progress))
		initial, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, initial.Runs, 1)
		require.NotNil(t, initial.Runs[0].ProgressDeadline)
		require.NotNil(t, initial.Runs[0].LastProgressAt)
		reportRun(t, s, ctx, m.ID, "", "heartbeat", runA)
		latest, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, latest.Runs, 1)
		assert.Equal(t, initial.Runs[0].ProgressDeadline, latest.Runs[0].ProgressDeadline)
		assert.Equal(t, initial.Runs[0].LastProgressAt, latest.Runs[0].LastProgressAt)
		assert.Equal(t, "Uploading", latest.Runs[0].ProgressMessage)
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, before.NextExpected, state.NextExpected)
		assert.Nil(t, state.LastPing)

		_, err = s.db.Exec(ctx, `UPDATE signal_runs SET started_at = now() - interval '20 minutes', progress_deadline = now() - interval '1 minute' WHERE signal_id = $1`, m.ID)
		require.NoError(t, err)
		// A report at or after an expired deadline cannot resurrect a stalled execution.
		reportRun(t, s, ctx, m.ID, "", "heartbeat", runA)
		reportRun(t, s, ctx, m.ID, "", "0", runA)
		state, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Missing, state.Status)
		assert.Equal(t, "Execution progress stalled", state.FailureReason)
		latest, err = s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, latest.Runs, 1)
		assert.Equal(t, signal.RunStalled, latest.Runs[0].Outcome)
		assert.Zero(t, latest.Statistics.Measured)
	})

	t.Run("unknown and unauthorized runs cannot be created by progress", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Secure progress"))
		token, err := security.Generate()
		require.NoError(t, err)
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Secure:        true,
			PingTokenHash: security.Digest(token),
			Limits:        signal.ExecutionLimits{HeartbeatTimeout: time.Minute},
		})
		r := protocol.RunReport{ID: runA, Action: protocol.RunProgress, ProgressMessage: "Work"}
		assert.ErrorIs(t, s.ReportExecution(ctx, m.ID, "", r), signal.ErrUnauthorized)
		assert.ErrorIs(t, s.ReportExecution(ctx, m.ID, token, r), signal.ErrUnknown)
		assert.ErrorIs(t, s.ReportExecution(ctx, m.ID, token, protocol.RunReport{Action: protocol.RunStart}), protocol.ErrInvalidRun)
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Waiting, state.Status)
		assert.Zero(t, state.RunningCount)
	})

	t.Run("liveness timeout makes an execution stalled", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Liveness"))
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Limits:        signal.ExecutionLimits{HeartbeatTimeout: time.Minute},
		})
		reportRun(t, s, ctx, m.ID, "", "start", runA)
		_, err := s.db.Exec(ctx, `UPDATE signal_runs SET started_at = now() - interval '2 minutes', heartbeat_deadline = now() - interval '1 minute' WHERE signal_id = $1`, m.ID)
		require.NoError(t, err)
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Missing, state.Status)
		assert.Equal(t, "Execution heartbeat expired", state.FailureReason)
		requireMarkMissing(t, s, ctx)
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		assert.Equal(t, signal.RunStalled, history.Runs[0].Outcome)
		assert.Equal(t, "Execution heartbeat expired", history.Runs[0].TimeoutReason)
	})
}

func TestExecutionLimitSnapshots(t *testing.T) {
	t.Parallel()

	t.Run("editing settings affects only new executions", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Snapshots"))
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Limits: signal.ExecutionLimits{
				RuntimeWarning:  time.Minute,
				ProgressTimeout: 5 * time.Minute,
			},
		})
		reportRun(t, s, ctx, m.ID, "", "start", runA)
		m.Limits.RuntimeWarning = 2 * time.Minute
		m.Limits.ProgressTimeout = 10 * time.Minute
		_, err := s.SaveSignal(ctx, replacementRequest(m))
		require.NoError(t, err)
		reportRun(t, s, ctx, m.ID, "", "progress", runA)
		reportRun(t, s, ctx, m.ID, "", "start", runB)
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 2)
		for _, r := range history.Runs {
			require.NotNil(t, r.WarningDeadline)
			require.NotNil(t, r.StartedAt)
			require.NotNil(t, r.ProgressDeadline)
			if r.RunID == runA {
				require.NotNil(t, r.LastProgressAt)
				assert.Equal(t, time.Minute, r.WarningDeadline.Sub(*r.StartedAt))
				assert.Equal(t, 5*time.Minute, r.ProgressDeadline.Sub(*r.LastProgressAt))
				continue
			}
			assert.Equal(t, runB, r.RunID)
			assert.Equal(t, 2*time.Minute, r.WarningDeadline.Sub(*r.StartedAt))
			assert.Equal(t, 10*time.Minute, r.ProgressDeadline.Sub(*r.StartedAt))
		}
	})

	t.Run("pause suspends both stall deadlines and warning", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Pause progress"))
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Limits: signal.ExecutionLimits{
				RuntimeWarning:   5 * time.Minute,
				HeartbeatTimeout: 5 * time.Minute,
				ProgressTimeout:  10 * time.Minute,
			},
		})
		reportRun(t, s, ctx, m.ID, "", "start", runA)
		require.NoError(t, s.PauseSignal(ctx, m.ID, signal.PauseRequest{Mode: signal.PauseManual}))
		now := time.Now().Truncate(time.Microsecond)
		start := now.Add(-time.Hour)
		paused := start.Add(time.Minute)
		_, err := s.db.Exec(ctx, `UPDATE signal_runs SET started_at = $2, warning_deadline = $3, heartbeat_deadline = $3, progress_deadline = $4 WHERE signal_id = $1`, m.ID, start, start.Add(5*time.Minute), start.Add(10*time.Minute))
		require.NoError(t, err)
		_, err = s.db.Exec(ctx, `UPDATE signal_state SET paused_at = $2 WHERE id = $1`, m.ID, paused)
		require.NoError(t, err)
		_, err = s.db.Exec(ctx, `UPDATE signal_pauses SET started_at = $2 WHERE signal_id = $1`, m.ID, paused)
		require.NoError(t, err)
		requireMarkMissing(t, s, ctx)
		require.NoError(t, s.ResumeSignal(ctx, m.ID))
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Active, state.Status)
		assert.Zero(t, state.SlowCount)
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		r := history.Runs[0]
		assert.Equal(t, signal.RunRunning, r.Outcome)
		require.NotNil(t, r.HeartbeatDeadline)
		require.NotNil(t, r.ProgressDeadline)
		require.NotNil(t, r.WarningDeadline)
		assert.True(t, r.HeartbeatDeadline.After(now))
		assert.Equal(t, 5*time.Minute, r.ProgressDeadline.Sub(*r.HeartbeatDeadline))
		assert.Equal(t, *r.HeartbeatDeadline, *r.WarningDeadline)
	})
}
