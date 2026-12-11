package signal

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type claimQueueFixture struct {
	claim       *DeliveryClaim
	claimErr    error
	completeErr error
	completed   bool
	failure     error
}

func (q *claimQueueFixture) ClaimDelivery(context.Context) (*DeliveryClaim, error) {
	return q.claim, q.claimErr
}

func (q *claimQueueFixture) CompleteDelivery(_ context.Context, _ *DeliveryClaim, failure error) (DeliveryResult, error) {
	q.completed = true
	q.failure = failure
	return DeliveryResult{Attempted: true, Failure: failure}, q.completeErr
}

func TestDeliverNext(t *testing.T) {
	t.Parallel()

	t.Run("skips external send when preparation fails", func(t *testing.T) {
		t.Parallel()
		failure := errors.New("receiver unavailable")
		q := &claimQueueFixture{claim: &DeliveryClaim{PreparationError: failure}}
		result, err := DeliverNext(t.Context(), q, func(context.Context, Receiver, Event) error {
			t.Fatal("unprepared claim must not be sent")
			return nil
		})
		require.NoError(t, err)
		assert.True(t, q.completed)
		assert.ErrorIs(t, result.Failure, failure)
	})

	t.Run("does not acknowledge after parent cancellation", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		q := &claimQueueFixture{claim: &DeliveryClaim{SendDeadline: time.Now().Add(time.Minute)}}
		_, err := DeliverNext(ctx, q, func(context.Context, Receiver, Event) error {
			cancel()
			return nil
		})
		require.ErrorIs(t, err, context.Canceled)
		assert.False(t, q.completed)
	})

	t.Run("bounds send and commits timeout while parent remains active", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			q := &claimQueueFixture{claim: &DeliveryClaim{SendDeadline: time.Now().Add(DeliveryAttemptTimeout)}}
			result, err := DeliverNext(t.Context(), q, func(ctx context.Context, _ Receiver, _ Event) error {
				<-ctx.Done()
				return ctx.Err()
			})
			require.NoError(t, err)
			assert.True(t, q.completed)
			assert.ErrorIs(t, result.Failure, context.DeadlineExceeded)
		})
	})

	t.Run("skips expired send budget", func(t *testing.T) {
		t.Parallel()
		q := &claimQueueFixture{claim: &DeliveryClaim{SendDeadline: time.Now().Add(-time.Second)}}
		_, err := DeliverNext(t.Context(), q, func(context.Context, Receiver, Event) error {
			t.Fatal("expired claim must not send")
			return nil
		})
		require.NoError(t, err)
		assert.True(t, q.completed)
		assert.ErrorIs(t, q.failure, context.DeadlineExceeded)
	})

	t.Run("reports completion storage failure separately", func(t *testing.T) {
		t.Parallel()
		failure := errors.New("storage unavailable")
		q := &claimQueueFixture{
			claim:       &DeliveryClaim{SendDeadline: time.Now().Add(time.Minute)},
			completeErr: failure,
		}
		_, err := DeliverNext(t.Context(), q, func(context.Context, Receiver, Event) error { return nil })
		require.ErrorIs(t, err, failure)
		assert.Equal(t, "complete delivery", workerOperation(err))
	})
}
