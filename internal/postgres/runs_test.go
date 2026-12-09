package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	// runA is a stable correlation identifier used by execution tests.
	runA = "00000000-0000-4000-8000-000000000001"
	// runB identifies a concurrent or subsequent execution.
	runB = "00000000-0000-4000-8000-000000000002"
	// runC identifies an execution started after a failure.
	runC = "00000000-0000-4000-8000-000000000003"
)

func TestExecutionLifecycle(t *testing.T) {
	t.Parallel()
	t.Run("concurrent runs cannot conceal a newer failure", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Runs"))
		m := createSignal(t, s, ctx, signal.Record{Title: "Backup", PingAlias: "backup", Schedule: signal.Schedule{ExpectedEvery: time.Hour}, MaxRuntime: time.Minute})
		reportRun(t, s, ctx, m.PingAlias, "", "start", runA)
		reportRun(t, s, ctx, m.ID, "", "start", runA)
		reportRun(t, s, ctx, m.ID, "", "start", runB)
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(2), state.RunningCount)
		assert.Nil(t, state.LastPing)
		assert.Equal(t, signal.Active, state.Status)
		require.NotNil(t, state.NextExpected)
		due := *state.NextExpected
		reportRun(t, s, ctx, m.ID, "", "7", runB)
		reportRun(t, s, ctx, m.ID, "", "0", runA)
		state, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Missing, state.Status)
		assert.Equal(t, "Non-zero exit code (7)", state.FailureReason)
		assert.Equal(t, int64(0), state.RunningCount)
		require.NotNil(t, state.NextExpected)
		assert.True(t, due.Equal(*state.NextExpected))
		reportRun(t, s, ctx, m.ID, "", "0", runA) // replay does not restore or add a completion
		reportRun(t, s, ctx, m.ID, "", "start", runC)
		state, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Missing, state.Status)
		reportRun(t, s, ctx, m.ID, "", "0", runC)
		state, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Active, state.Status)
		assert.Empty(t, state.FailureReason)
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		assert.Len(t, history.Runs, 3)
		assert.Equal(t, int64(3), history.Statistics.Total)
		assert.Equal(t, int64(2), history.Statistics.Succeeded)
		assert.Equal(t, int64(3), history.Statistics.Measured)
	})
	t.Run("runtime expiry wakes the scheduler even while missing", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Timeouts"))
		m := createSignal(t, s, ctx, signal.Record{Title: "Backup", Schedule: signal.Schedule{ExpectedEvery: time.Hour}, MaxRuntime: 10 * time.Minute})
		reportRun(t, s, ctx, m.ID, "", "start", runA)
		reportRun(t, s, ctx, m.ID, "", "start", runB)
		// Backdate the first execution instead of introducing timing-dependent sleeps.
		_, err := s.db.Exec(ctx, `UPDATE signal_runs SET started_at = now() - interval '20 minutes', deadline = now() - interval '10 minutes' WHERE signal_id = $1 AND run_id = $2::uuid`, m.ID, runA)
		require.NoError(t, err)
		next, err := s.NextSignalDeadline(ctx)
		require.NoError(t, err)
		assert.True(t, next.Before(time.Now()))
		require.NoError(t, s.MarkMissing(ctx))
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Missing, state.Status)
		assert.Equal(t, "Runtime exceeded", state.FailureReason)
		assert.Equal(t, int64(1), state.RunningCount)
		reportRun(t, s, ctx, m.ID, "", "0", runA)
		// The other run remains scheduled even though the signal is already alerting.
		next, err = s.NextSignalDeadline(ctx)
		require.NoError(t, err)
		assert.False(t, next.IsZero())
		_, err = s.db.Exec(ctx, `UPDATE signal_runs SET started_at = now() - interval '20 minutes', deadline = now() - interval '1 minute' WHERE signal_id = $1 AND run_id = $2::uuid`, m.ID, runB)
		require.NoError(t, err)
		require.NoError(t, s.MarkMissing(ctx))
		require.NoError(t, s.MarkMissing(ctx))
		history, err := s.ExecutionHistory(ctx, m.ID, "30d")
		require.NoError(t, err)
		require.Len(t, history.Runs, 2)
		assert.Equal(t, signal.RunTimedOut, history.Runs[0].Outcome)
		assert.Equal(t, signal.RunTimedOut, history.Runs[1].Outcome)
		assert.Equal(t, int64(0), history.Statistics.Measured)
		assert.Equal(t, []string{"missing"}, failureEventKinds(t, s, ctx, m.ID))
	})
	t.Run("correlated reports are authenticated and out of order completion is terminal", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Secured"))
		token, err := security.Generate()
		require.NoError(t, err)
		m := createSignal(t, s, ctx, signal.Record{Title: "Backup", Schedule: signal.Schedule{ExpectedEvery: time.Hour}, Secure: true, PingTokenHash: security.Digest(token)})
		r, err := signal.ParseRunReport("start", runA)
		require.NoError(t, err)
		require.ErrorIs(t, s.ReportExecution(ctx, m.ID, "", r), signal.ErrUnauthorized)
		reportRun(t, s, ctx, m.ID, token, "0", runA)
		reportRun(t, s, ctx, m.ID, token, "start", runA)
		reportRun(t, s, ctx, m.ID, token, "0", runA)
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		assert.Nil(t, history.Runs[0].StartedAt)
		assert.Equal(t, signal.RunSucceeded, history.Runs[0].Outcome)
		assert.Zero(t, history.Statistics.Measured)
		other := scoped(t, "admin", createGroup(t, s, "Other"))
		_, err = s.ExecutionHistory(other, m.ID, "24h")
		assert.ErrorIs(t, err, signal.ErrUnknown)
	})
	t.Run("implicit start is correlated and legacy pings continue working", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Implicit"))
		m := createSignal(t, s, ctx, signal.Record{Title: "Backup", Schedule: signal.Schedule{ExpectedEvery: time.Hour}})
		reportRun(t, s, ctx, m.ID, "", "start", "")
		reportRun(t, s, ctx, m.ID, "", "start", "")
		require.NoError(t, s.Ping(ctx, m.ID, ""))
		require.NoError(t, s.Ping(ctx, m.ID, ""))
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		assert.Len(t, history.Runs, 2)
		assert.Equal(t, int64(1), history.Statistics.Measured)
		assert.Equal(t, int64(2), history.Statistics.Succeeded)
	})
}

func reportRun(t *testing.T, s *Store, ctx context.Context, address, token, action, id string) {
	t.Helper()
	r, err := signal.ParseRunReport(action, id)
	require.NoError(t, err)
	require.NoError(t, s.ReportExecution(ctx, address, token, r))
}
