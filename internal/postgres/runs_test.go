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
		m := createSignal(t, s, ctx, signal.Record{
			Title:      "Backup",
			PingAlias:  "backup",
			MaxRuntime: time.Minute,
			Schedule:   signal.Schedule{ExpectedEvery: time.Hour},
		})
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
		m := createSignal(t, s, ctx, signal.Record{
			Title:      "Backup",
			MaxRuntime: 10 * time.Minute,
			Schedule:   signal.Schedule{ExpectedEvery: time.Hour},
		})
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
		m := createSignal(t, s, ctx, signal.Record{
			Title:         "Backup",
			Secure:        true,
			PingTokenHash: security.Digest(token),
			Schedule:      signal.Schedule{ExpectedEvery: time.Hour},
		})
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

func TestFailureMessagePersistence(t *testing.T) {
	t.Parallel()

	t.Run("opt in snapshots the first failure and records subsequent diagnostics", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Messages"))
		r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: signal.ReceiverWebhook})
		m := createSignal(t, s, ctx, signal.Record{
			Title:           "Backup",
			Receivers:       []string{r.ID},
			FailureMessages: true,
			Schedule:        signal.Schedule{ExpectedEvery: time.Hour},
		})
		assert.True(t, m.FailureMessages)
		report := signal.RunReport{
			Action:         signal.RunFailure,
			ID:             runA,
			FailureMessage: "Disk full",
		}
		require.NoError(t, s.ReportExecution(ctx, m.ID, "", report))
		report.FailureMessage = "Duplicate must not replace the original"
		require.NoError(t, s.ReportExecution(ctx, m.ID, "", report))
		report.ID = runB
		report.FailureMessage = "Still full"
		require.NoError(t, s.ReportExecution(ctx, m.ID, "", report))
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 2)
		messages := []string{history.Runs[0].FailureMessage, history.Runs[1].FailureMessage}
		assert.ElementsMatch(t, []string{"Disk full", "Still full"}, messages)
		page, err := s.History(ctx, signal.HistoryQuery{
			Kind:     signal.HistoryLifecycle,
			SignalID: m.ID,
			Search:   "Still full",
		})
		require.NoError(t, err)
		require.Len(t, page.Entries, 1)
		assert.Equal(t, signal.EventFailure, page.Entries[0].Kind)
		assert.Equal(t, "Still full", page.Entries[0].FailureMessage)
		result, err := s.DeliverNext(ctx, func(_ context.Context, _ signal.Receiver, event signal.Event) error {
			assert.Equal(t, "Disk full", event.FailureMessage)
			assert.Equal(t, "Explicit failure report", event.Reason)
			return nil
		})
		require.NoError(t, err)
		require.NoError(t, result.Failure)
		assert.True(t, result.Attempted)
	})

	t.Run("disabled storage and unauthorized requests", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Disabled messages"))
		token, err := security.Generate()
		require.NoError(t, err)
		m := createSignal(t, s, ctx, signal.Record{
			Title:         "Backup",
			Secure:        true,
			PingTokenHash: security.Digest(token),
			Schedule:      signal.Schedule{ExpectedEvery: time.Hour},
		})
		report := signal.RunReport{Action: signal.RunFailure, FailureMessage: "Do not retain this"}
		require.ErrorIs(t, s.ReportExecution(ctx, m.ID, "", report), signal.ErrUnauthorized)
		require.NoError(t, s.ReportExecution(ctx, m.ID, token, report))
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		assert.Empty(t, history.Runs[0].FailureMessage)
		page, err := s.History(ctx, signal.HistoryQuery{
			Kind:     signal.HistoryLifecycle,
			SignalID: m.ID,
			Search:   "Do not retain",
		})
		require.NoError(t, err)
		assert.Empty(t, page.Entries)
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Missing, state.Status)
	})

	t.Run("manual pause retains diagnostic but suppresses alert", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Paused messages"))
		m := createSignal(t, s, ctx, signal.Record{
			Title:           "Backup",
			FailureMessages: true,
			Schedule:        signal.Schedule{ExpectedEvery: time.Hour},
		})
		require.NoError(t, s.PauseSignal(ctx, m.ID, signal.PauseRequest{Mode: signal.PauseManual}))
		require.NoError(t, s.ReportExecution(ctx, m.ID, "", signal.RunReport{Action: signal.RunFailure, FailureMessage: "Disk full"}))
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Paused, state.Status)
		page, err := s.History(ctx, signal.HistoryQuery{
			Kind:     signal.HistoryLifecycle,
			SignalID: m.ID,
			Search:   "Disk full",
		})
		require.NoError(t, err)
		require.Len(t, page.Entries, 1)
		assert.Equal(t, signal.EventFailure, page.Entries[0].Kind)
		assert.Equal(t, "Disk full", page.Entries[0].FailureMessage)
	})
}

func TestExecutionSummaryPersistence(t *testing.T) {
	t.Parallel()

	t.Run("restoration snapshots summary and duplicate cannot overwrite", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Summaries"))
		receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: signal.ReceiverWebhook})
		m := createSignal(t, s, ctx, signal.Record{
			Title:            "Backup",
			Schedule:         signal.Schedule{ExpectedEvery: time.Hour},
			SuccessSummaries: true,
			Receivers:        []string{receiver.ID},
		})
		assert.True(t, m.SuccessSummaries)
		require.NoError(t, s.Fail(ctx, m.ID, ""))
		report := signal.RunReport{ID: runA, Action: signal.RunSuccess, ExecutionSummary: "Backed up 428 files"}
		require.NoError(t, s.ReportExecution(ctx, m.ID, "", report))
		report.ExecutionSummary = "Duplicate text"
		require.NoError(t, s.ReportExecution(ctx, m.ID, "", report))
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 2)
		assert.EqualValues(t, 1, history.Statistics.Succeeded)
		for _, run := range history.Runs {
			if run.Outcome == signal.RunSucceeded {
				assert.Equal(t, "Backed up 428 files", run.ExecutionSummary)
			}
		}
		page, err := s.History(ctx, signal.HistoryQuery{Kind: signal.HistoryAll, SignalID: m.ID, Search: "428 files"})
		require.NoError(t, err)
		require.Len(t, page.Entries, 1)
		assert.Equal(t, signal.EventRestored, page.Entries[0].Kind)
		assert.Equal(t, "Backed up 428 files", page.Entries[0].ExecutionSummary)
		var events []signal.Event
		for range 2 {
			result, err := s.DeliverNext(ctx, func(_ context.Context, _ signal.Receiver, event signal.Event) error {
				events = append(events, event)
				return nil
			})
			require.NoError(t, err)
			require.True(t, result.Attempted)
			require.NoError(t, result.Failure)
		}
		require.Len(t, events, 2)
		assert.Equal(t, signal.EventMissing, events[0].Kind)
		assert.Empty(t, events[0].ExecutionSummary)
		assert.Equal(t, signal.EventRestored, events[1].Kind)
		assert.Equal(t, "Backed up 428 files", events[1].ExecutionSummary)
	})

	t.Run("disabled setting discards text and unauthorized request is rejected", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Disabled summaries"))
		token, err := security.Generate()
		require.NoError(t, err)
		m := createSignal(t, s, ctx, signal.Record{
			Title:         "Backup",
			Schedule:      signal.Schedule{ExpectedEvery: time.Hour},
			Secure:        true,
			PingTokenHash: security.Digest(token),
		})
		report := signal.RunReport{ID: runA, Action: signal.RunSuccess, ExecutionSummary: "Do not retain"}
		require.ErrorIs(t, s.ReportExecution(ctx, m.ID, "", report), signal.ErrUnauthorized)
		require.NoError(t, s.ReportExecution(ctx, m.ID, token, report))
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		assert.Empty(t, history.Runs[0].ExecutionSummary)
		page, err := s.History(ctx, signal.HistoryQuery{Kind: signal.HistoryAll, SignalID: m.ID, Search: "Do not retain"})
		require.NoError(t, err)
		assert.Empty(t, page.Entries)
	})

	t.Run("started execution retains summary during manual pause", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Paused summaries"))
		m := createSignal(t, s, ctx, signal.Record{
			Title:            "Backup",
			Schedule:         signal.Schedule{ExpectedEvery: time.Hour},
			SuccessSummaries: true,
		})
		reportRun(t, s, ctx, m.ID, "", "start", runA)
		require.NoError(t, s.PauseSignal(ctx, m.ID, signal.PauseRequest{Mode: signal.PauseManual}))
		require.NoError(t, s.ReportExecution(ctx, m.ID, "", signal.RunReport{ID: runA, Action: signal.RunSuccess, ExecutionSummary: "Finished during pause"}))
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		assert.Equal(t, "Finished during pause", history.Runs[0].ExecutionSummary)
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Paused, state.Status)
		page, err := s.History(ctx, signal.HistoryQuery{Kind: signal.HistoryPings, SignalID: m.ID, Search: "Finished during pause"})
		require.NoError(t, err)
		require.Len(t, page.Entries, 1)
		assert.Equal(t, "Finished during pause", page.Entries[0].ExecutionSummary)
	})
}
