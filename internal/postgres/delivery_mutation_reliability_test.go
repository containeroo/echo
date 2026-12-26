package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeliveryClaimDuringSignalMutation(t *testing.T) {
	t.Parallel()

	t.Run("pause cancels claimed and queued notifications", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Pause delivery")), 10*time.Second)
		defer cancel()
		record, _, claim := claimPendingDelivery(t, s, ctx)
		require.NoError(t, s.PauseSignal(ctx, record.ID, signal.PauseRequest{Mode: signal.PauseManual}))
		assertCancelledClaim(t, s, ctx, claim)
		state, err := s.Signal(ctx, record.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Paused, state.Status)

		require.NoError(t, s.ResumeSignal(ctx, record.ID))
		require.NoError(t, s.Fail(ctx, record.ID, ""))
		fresh, err := s.ClaimDelivery(ctx)
		require.NoError(t, err)
		require.NotNil(t, fresh)
		assert.NotEqual(t, claim.Event.DeliveryID, fresh.Event.DeliveryID)
		result, err := s.CompleteDelivery(ctx, fresh, nil)
		require.NoError(t, err)
		assert.Equal(t, signal.DeliveryDelivered, result.Status)
	})

	t.Run("move cancels old group deliveries and uses the new assignment", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		source := createGroup(t, s, "Source")
		destination := createGroup(t, s, "Destination")
		ctx, cancel := context.WithTimeout(scoped(t, "admin", source), 10*time.Second)
		defer cancel()
		newScope, cancelDestination := context.WithTimeout(scoped(t, "admin", destination), 10*time.Second)
		defer cancelDestination()
		record, receiver, claim := claimPendingDelivery(t, s, ctx)
		replacement := createReceiver(t, s, newScope, signal.Receiver{Name: "New receiver", Kind: signal.ReceiverWebhook})
		require.NoError(t, s.MoveSignal(ctx, "admin", source, destination, record.ID, []string{replacement.ID}))
		assertCancelledClaim(t, s, ctx, claim)

		saved, err := s.Signal(newScope, record.ID)
		require.NoError(t, err)
		assert.Equal(t, record.PingPath(), saved.PingPath())
		assert.Equal(t, []string{replacement.ID}, saved.Receivers)
		_, err = s.Signal(ctx, record.ID)
		require.ErrorIs(t, err, signal.ErrUnknown)

		require.NoError(t, s.Fail(newScope, record.ID, ""))
		next, err := s.ClaimDelivery(newScope)
		require.NoError(t, err)
		require.NotNil(t, next)
		assert.Equal(t, replacement.ID, next.Receiver.ID)
		assert.NotEqual(t, receiver.ID, next.Receiver.ID)
		assert.Equal(t, destination, next.Event.GroupID)
		result, err := s.CompleteDelivery(newScope, next, nil)
		require.NoError(t, err)
		assert.Equal(t, signal.DeliveryDelivered, result.Status)
	})

	t.Run("deleting a signal does not recreate its history on late acknowledgement", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Delete delivery")), 10*time.Second)
		defer cancel()
		record, _, claim := claimPendingDelivery(t, s, ctx)
		require.NoError(t, s.DeleteSignal(ctx, record.ID))
		result, err := s.CompleteDelivery(ctx, claim, errors.New("late failure"))
		require.NoError(t, err)
		assert.False(t, result.Attempted)
		var queued, history, attempts int
		require.NoError(t, s.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM deliveries), (SELECT count(*) FROM notification_deliveries), (SELECT count(*) FROM delivery_attempts)`).Scan(&queued, &history, &attempts))
		assert.Zero(t, queued)
		assert.Zero(t, history)
		assert.Zero(t, attempts)
	})
}

func TestDeliveryRetryUsesUpdatedReceiver(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Edit receiver")), 10*time.Second)
	defer cancel()
	_, receiver, claim := claimPendingDelivery(t, s, ctx)
	settings, err := s.Receiver(ctx, receiver.ID)
	require.NoError(t, err)
	originalURL := claim.Receiver.Settings.URL
	settings.Settings.URL = "https://new.example.invalid/notify"
	_, err = s.SaveReceiver(ctx, settings)
	require.NoError(t, err)
	assert.Equal(t, originalURL, claim.Receiver.Settings.URL)

	result, err := s.CompleteDelivery(ctx, claim, errors.New("original destination failed"))
	require.NoError(t, err)
	require.Equal(t, signal.DeliveryRetrying, result.Status)
	_, err = s.db.Exec(ctx, `UPDATE deliveries SET next_attempt = now() - interval '1 second' WHERE event_id = $1`, claim.EventID)
	require.NoError(t, err)
	retry, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.NotNil(t, retry)
	assert.Equal(t, claim.Event.DeliveryID, retry.Event.DeliveryID)
	assert.Equal(t, settings.Settings.URL, retry.Receiver.Settings.URL)
	assert.NotEqual(t, claim.Token, retry.Token)
	result, err = s.CompleteDelivery(ctx, retry, nil)
	require.NoError(t, err)
	assert.Equal(t, signal.DeliveryDelivered, result.Status)
	assert.Equal(t, 2, result.Attempt)
}

// claimPendingDelivery prepares a missing notification and queues its subsequent restoration.
func claimPendingDelivery(t *testing.T, s *Store, ctx context.Context) (signal.Record, signal.ReceiverMetadata, *signal.DeliveryClaim) {
	t.Helper()
	receiver := createReceiver(t, s, ctx, signal.Receiver{
		Name: "Receiver", Kind: signal.ReceiverWebhook,
		Settings: signal.ReceiverSettings{URL: "https://old.example.invalid/notify"},
	})
	record := createSignal(t, s, ctx, signal.SaveRequest{
		Title: "Backup", ExpectedEvery: time.Hour, Receivers: []string{receiver.ID},
	})
	require.NoError(t, s.Fail(ctx, record.ID, ""))
	require.NoError(t, s.Ping(ctx, record.ID, ""))
	claim, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.NotNil(t, claim)
	require.NoError(t, claim.PreparationError)
	require.Equal(t, signal.EventMissing, claim.Event.Kind)
	return record, receiver, claim
}

// assertCancelledClaim verifies that a late failure cannot recreate cancelled queue work or consume an attempt.
func assertCancelledClaim(t *testing.T, s *Store, ctx context.Context, claim *signal.DeliveryClaim) {
	t.Helper()
	result, err := s.CompleteDelivery(ctx, claim, errors.New("late failure"))
	require.NoError(t, err)
	assert.False(t, result.Attempted)
	var cancelled, attempts, queued int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*) FILTER (WHERE status = 'cancelled'), coalesce(sum(attempts), 0),
       (SELECT count(*) FROM deliveries)
FROM notification_deliveries WHERE receiver_id = $1
`, claim.Receiver.ID).Scan(&cancelled, &attempts, &queued))
	assert.Equal(t, 2, cancelled)
	assert.Zero(t, attempts)
	assert.Zero(t, queued)
}
