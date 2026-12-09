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

func TestFailureMessagePersistence(t *testing.T) {
	t.Parallel()
	t.Run("opt in snapshots the first failure and records subsequent diagnostics", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Messages"))
		r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: signal.ReceiverWebhook})
		m := createSignal(t, s, ctx, signal.Record{Title: "Backup", Schedule: signal.Schedule{ExpectedEvery: time.Hour}, Receivers: []string{r.ID}, FailureMessages: true})
		assert.True(t, m.FailureMessages)
		report := signal.RunReport{Action: signal.RunFailure, ID: runA, FailureMessage: "Disk full"}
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
		page, err := s.History(ctx, signal.HistoryQuery{Kind: signal.HistoryLifecycle, SignalID: m.ID, Search: "Still full"})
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
		m := createSignal(t, s, ctx, signal.Record{Title: "Backup", Schedule: signal.Schedule{ExpectedEvery: time.Hour}, Secure: true, PingTokenHash: security.Digest(token)})
		report := signal.RunReport{Action: signal.RunFailure, FailureMessage: "Do not retain this"}
		require.ErrorIs(t, s.ReportExecution(ctx, m.ID, "", report), signal.ErrUnauthorized)
		require.NoError(t, s.ReportExecution(ctx, m.ID, token, report))
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		assert.Empty(t, history.Runs[0].FailureMessage)
		page, err := s.History(ctx, signal.HistoryQuery{Kind: signal.HistoryLifecycle, SignalID: m.ID, Search: "Do not retain"})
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
		m := createSignal(t, s, ctx, signal.Record{Title: "Backup", Schedule: signal.Schedule{ExpectedEvery: time.Hour}, FailureMessages: true})
		require.NoError(t, s.PauseSignal(ctx, m.ID, signal.PauseRequest{Mode: signal.PauseManual}))
		require.NoError(t, s.ReportExecution(ctx, m.ID, "", signal.RunReport{Action: signal.RunFailure, FailureMessage: "Disk full"}))
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Paused, state.Status)
		page, err := s.History(ctx, signal.HistoryQuery{Kind: signal.HistoryLifecycle, SignalID: m.ID, Search: "Disk full"})
		require.NoError(t, err)
		require.Len(t, page.Entries, 1)
		assert.Equal(t, signal.EventFailure, page.Entries[0].Kind)
		assert.Equal(t, "Disk full", page.Entries[0].FailureMessage)
	})
}
