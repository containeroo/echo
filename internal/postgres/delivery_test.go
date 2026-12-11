package postgres

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeliveryOutcome(t *testing.T) {
	t.Parallel()

	policy := signal.DefaultRetryPolicy()
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	failure := errors.New("delivery failed")

	t.Run("success", func(t *testing.T) {
		t.Parallel()

		status, next, finished := deliveryOutcome(policy, 1, now, nil)
		assert.Equal(t, signal.DeliveryDelivered, status)
		assert.Nil(t, next)
		require.NotNil(t, finished)
		assert.Equal(t, now, *finished)
	})

	t.Run("retry", func(t *testing.T) {
		t.Parallel()

		status, next, finished := deliveryOutcome(policy, 1, now, failure)
		assert.Equal(t, signal.DeliveryRetrying, status)
		assert.Nil(t, finished)
		require.NotNil(t, next)
		assert.Equal(t, now.Add(policy.InitialDelay), *next)
	})

	t.Run("exhausted", func(t *testing.T) {
		t.Parallel()

		status, next, finished := deliveryOutcome(policy, policy.MaxAttempts, now, failure)
		assert.Equal(t, signal.DeliveryExhausted, status)
		assert.Nil(t, next)
		require.NotNil(t, finished)
		assert.Equal(t, now, *finished)
	})
}

func TestUnavailableSecretDeliveryExhaustsBudget(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Delivery"))
	name := fmt.Sprintf("ECHO__SECRET__MISSING_%d", time.Now().UnixNano())
	input := secret.Input{
		Name:   "token",
		Source: secret.Environment,
		Value:  name,
	}
	require.NoError(t, s.CreateSecret(ctx, input))

	r := createReceiver(t, s, ctx, signal.Receiver{
		Name: "Ops",
		Kind: signal.ReceiverWebhook,
		Settings: signal.ReceiverSettings{
			URL:     "https://example.org",
			Headers: map[string]string{"Authorization": "Bearer ${token}"},
		},
	})
	queueSecretDelivery(t, s, ctx, r.ID)

	called := false
	for range s.retryPolicy.MaxAttempts {
		_, err := s.db.Exec(ctx, `UPDATE deliveries SET next_attempt = now() - interval '1 second'`)
		require.NoError(t, err)

		result, err := signal.DeliverNext(ctx, s, func(context.Context, signal.Receiver, signal.Event) error {
			called = true
			return nil
		})
		require.NoError(t, err)
		require.True(t, result.Attempted)
		require.ErrorIs(t, result.Failure, secret.ErrUnavailable)
	}
	assert.False(t, called)

	page, err := s.History(ctx, signal.HistoryQuery{Kind: "notification"})
	require.NoError(t, err)
	require.Len(t, page.Entries, 1)
	entry := page.Entries[0]
	assert.Equal(t, signal.DeliveryExhausted, entry.Status)
	assert.Equal(t, s.retryPolicy.MaxAttempts, entry.AttemptCount)

	var pending int
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM deliveries WHERE receiver_id = $1`, r.ID).Scan(&pending)
	require.NoError(t, err)
	assert.Zero(t, pending)
}
