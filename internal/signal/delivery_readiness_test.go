package signal

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeliveryReadiness(t *testing.T) {
	t.Parallel()

	t.Run("one healthy worker keeps the session ready", func(t *testing.T) {
		t.Parallel()
		var ready bool
		state := deliveryReadiness{onReady: func(value bool) { ready = value }}
		first := readyDeliveryStore{readiness: &state}
		second := readyDeliveryStore{readiness: &state}

		first.report(true)
		assert.True(t, ready)
		first.report(true)
		second.report(true)
		first.report(false)
		assert.True(t, ready)
		second.report(false)
		assert.False(t, ready)
		second.report(false)
		assert.Zero(t, state.healthy)
	})

	t.Run("idle worker needs a successful deadline read", func(t *testing.T) {
		t.Parallel()
		var ready bool
		state := deliveryReadiness{onReady: func(value bool) { ready = value }}
		queue := &deliveryQueueFixture{}
		worker := readyDeliveryStore{DeliveryStore: queue, readiness: &state}

		claim, err := worker.ClaimDelivery(t.Context())
		require.NoError(t, err)
		require.Nil(t, claim)
		assert.False(t, ready)

		_, err = worker.NextDeliveryDeadline(t.Context())
		require.NoError(t, err)
		assert.True(t, ready)

		queue.failure = errors.New("storage unavailable")
		_, err = worker.ClaimDelivery(t.Context())
		require.Error(t, err)
		assert.False(t, ready)
	})

	t.Run("successful claim is ready even before external send", func(t *testing.T) {
		t.Parallel()
		var ready bool
		state := deliveryReadiness{onReady: func(value bool) { ready = value }}
		failure := errors.New("remote notification rejected")
		queue := &deliveryQueueFixture{remaining: []DeliveryResult{{Attempted: true, Failure: failure}}}
		worker := readyDeliveryStore{DeliveryStore: queue, readiness: &state}

		claim, err := worker.ClaimDelivery(t.Context())
		require.NoError(t, err)
		require.NotNil(t, claim)
		assert.True(t, ready)

		result, err := worker.CompleteDelivery(t.Context(), claim, failure)
		require.NoError(t, err)
		assert.ErrorIs(t, result.Failure, failure)
		assert.True(t, ready)
	})
}
