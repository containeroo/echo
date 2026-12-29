package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetSignalReceiverEnabled(t *testing.T) {
	t.Parallel()

	t.Run("mute cancels only this signal and does not replay events", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		id := createGroup(t, s, "Mute")
		ctx := scoped(t, "admin", id)
		receiver := createReceiver(t, s, globalScope(t, "admin"), signal.Receiver{
			Name: "Global",
			Kind: signal.ReceiverWebhook,
		})
		first := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "First",
			ExpectedEvery: time.Hour,
			Receivers:     []string{receiver.ID},
		})
		second := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Second",
			ExpectedEvery: time.Hour,
			Receivers:     []string{receiver.ID},
		})
		require.NoError(t, s.Fail(ctx, first.ID, ""))
		require.NoError(t, s.Fail(ctx, second.ID, ""))
		require.NoError(t, s.SetSignalReceiverEnabled(ctx, first.ID, receiver.ID, false))
		require.NoError(t, s.SetSignalReceiverEnabled(ctx, first.ID, receiver.ID, false))

		records, err := s.Signals(ctx)
		require.NoError(t, err)
		require.Len(t, records, 2)
		assert.Equal(t, []string{receiver.ID}, records[0].Receivers)
		assert.Equal(t, []string{receiver.ID}, records[0].DisabledReceivers)
		assert.Empty(t, records[1].DisabledReceivers)
		var status string
		err = s.db.QueryRow(ctx, `
SELECT h.status FROM notification_deliveries h
JOIN signal_events e ON e.id = h.event_id
WHERE e.signal_id = $1
`, first.ID).Scan(&status)
		require.NoError(t, err)
		assert.Equal(t, "cancelled", status)

		// Recovery while muted still updates health, but must not enqueue a notification.
		require.NoError(t, s.Ping(ctx, first.ID, ""))
		require.NoError(t, s.SetSignalReceiverEnabled(ctx, first.ID, receiver.ID, true))
		var queued int
		err = s.db.QueryRow(ctx, `SELECT count(*) FROM deliveries`).Scan(&queued)
		require.NoError(t, err)
		assert.Equal(t, 1, queued)
		require.NoError(t, s.Fail(ctx, first.ID, ""))
		err = s.db.QueryRow(ctx, `SELECT count(*) FROM deliveries`).Scan(&queued)
		require.NoError(t, err)
		assert.Equal(t, 2, queued)
	})

	t.Run("assignment permissions and transfer preserve muted global receiver", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		source := createGroup(t, s, "Source")
		destination := createGroup(t, s, "Destination")
		ctx := scoped(t, "admin", source)
		receiver := createReceiver(t, s, globalScope(t, "admin"), signal.Receiver{
			Name: "Global",
			Kind: signal.ReceiverWebhook,
		})
		record := createSignal(t, s, ctx, signal.SaveRequest{
			Title:             "Transfer",
			ExpectedEvery:     time.Hour,
			Receivers:         []string{receiver.ID},
			DisabledReceivers: []string{receiver.ID},
		})
		require.NoError(t, s.CreateLocalUser(t.Context(), "viewer", "hash"))
		require.NoError(t, s.SetMembership(t.Context(), "admin", source, "viewer", group.Viewer))
		assert.ErrorIs(t, s.SetSignalReceiverEnabled(scoped(t, "viewer", source), record.ID, receiver.ID, true), group.ErrForbidden)
		assert.ErrorIs(t, s.SetSignalReceiverEnabled(scoped(t, "admin", destination), record.ID, receiver.ID, true), signal.ErrUnknown)
		assert.ErrorIs(t, s.SetSignalReceiverEnabled(ctx, record.ID, "unassigned", true), signal.ErrUnknown)
		require.NoError(t, s.MoveSignal(ctx, "admin", source, destination, record.ID, nil))
		moved, err := s.Signals(scoped(t, "admin", destination))
		require.NoError(t, err)
		require.Len(t, moved, 1)
		assert.Equal(t, []string{receiver.ID}, moved[0].DisabledReceivers)
	})
}

func TestAssignSignalReceiver(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Source"))
	other := scoped(t, "admin", createGroup(t, s, "Other"))
	dest := createReceiver(t, s, ctx, signal.Receiver{Name: "Alerts", Kind: signal.ReceiverWebhook})
	foreign := createReceiver(t, s, other, signal.Receiver{Name: "Other alerts", Kind: signal.ReceiverWebhook})
	job := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
	require.Error(t, s.AssignSignalReceiver(ctx, job.ID, foreign.ID))
	require.Error(t, s.AssignSignalReceiver(other, job.ID, foreign.ID))
	require.NoError(t, s.AssignSignalReceiver(ctx, job.ID, dest.ID))
	require.NoError(t, s.SetSignalReceiverEnabled(ctx, job.ID, dest.ID, false))
	require.NoError(t, s.AssignSignalReceiver(ctx, job.ID, dest.ID))
	rows, err := s.Signals(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, []string{dest.ID}, rows[0].Receivers)
	assert.Equal(t, []string{dest.ID}, rows[0].DisabledReceivers)
}
