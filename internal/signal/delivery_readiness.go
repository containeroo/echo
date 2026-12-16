package signal

import (
	"context"
	"sync"
	"time"
)

// deliveryReadiness combines independent delivery workers within one subscription.
type deliveryReadiness struct {
	// mu serializes health transitions and publication of aggregate readiness.
	mu sync.Mutex
	// healthy counts the workers whose last storage operation succeeded.
	healthy int
	// onReady publishes whether at least one worker can process queued work.
	onReady func(bool)
}

// readyDeliveryStore observes durable operations without treating rejected remote sends as unhealthy.
type readyDeliveryStore struct {
	DeliveryStore
	// readiness holds the aggregate state for the current subscription.
	readiness *deliveryReadiness
	// healthy is the state of this worker, protected by the aggregate mutex.
	healthy bool
}

// report publishes a worker transition and preserves readiness while another worker is healthy.
func (q *readyDeliveryStore) report(healthy bool) {
	r := q.readiness
	r.mu.Lock()
	defer r.mu.Unlock()

	if q.healthy == healthy {
		return
	}
	q.healthy = healthy
	if healthy {
		r.healthy++
	}
	if !healthy {
		r.healthy--
	}
	if r.onReady != nil {
		r.onReady(r.healthy > 0)
	}
}

// ClaimDelivery reports successful leases before potentially slow external sends.
func (q *readyDeliveryStore) ClaimDelivery(ctx context.Context) (*DeliveryClaim, error) {
	claim, err := q.DeliveryStore.ClaimDelivery(ctx)
	if claim != nil || err != nil {
		q.report(err == nil && ctx.Err() == nil)
	}

	return claim, err
}

// CompleteDelivery reports storage failures independently of the external delivery outcome.
func (q *readyDeliveryStore) CompleteDelivery(ctx context.Context, claim *DeliveryClaim, failure error) (DeliveryResult, error) {
	result, err := q.DeliveryStore.CompleteDelivery(ctx, claim, failure)
	q.report(err == nil && ctx.Err() == nil)

	return result, err
}

// NextDeliveryDeadline reports idle queue availability after a successful deadline read.
func (q *readyDeliveryStore) NextDeliveryDeadline(ctx context.Context) (time.Time, error) {
	deadline, err := q.DeliveryStore.NextDeliveryDeadline(ctx)
	q.report(err == nil && ctx.Err() == nil)

	return deadline, err
}
