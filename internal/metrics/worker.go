package metrics

import (
	"context"

	"github.com/containeroo/echo/internal/signal"
)

// InstrumentQueue observes committed delivery operations and elected worker leadership.
func (r *Registry) InstrumentQueue(queue signal.Queue) signal.Queue {
	if !r.isEnabled() {
		return queue
	}
	return &instrumentedQueue{Queue: queue, registry: r}
}

// instrumentedQueue forwards storage operations and observes committed worker operations.
type instrumentedQueue struct {
	// Queue supplies durable scheduling and notification operations.
	signal.Queue
	// registry owns worker and delivery metrics.
	registry *Registry
}

// WithWorkerLeadership sets the leader gauge only while the elected session is running.
func (q *instrumentedQueue) WithWorkerLeadership(ctx context.Context, run func(context.Context, <-chan struct{}, <-chan struct{})) error {
	return q.Queue.WithWorkerLeadership(ctx, func(leader context.Context, schedule, delivery <-chan struct{}) {
		q.registry.workerLeader.Set(1)
		defer q.registry.workerLeader.Set(0)
		run(leader, schedule, delivery)
	})
}

// ClaimDelivery counts recovery only after a replacement lease has committed.
func (q *instrumentedQueue) ClaimDelivery(ctx context.Context) (*signal.DeliveryClaim, error) {
	claim, err := q.Queue.ClaimDelivery(ctx)
	if err == nil && claim != nil && claim.Recovered {
		q.registry.leaseRecoveries.Inc()
	}
	return claim, err
}

// CompleteDelivery counts committed attempt outcomes, excluding stale acknowledgements and storage failures.
func (q *instrumentedQueue) CompleteDelivery(ctx context.Context, claim *signal.DeliveryClaim, failure error) (signal.DeliveryResult, error) {
	result, err := q.Queue.CompleteDelivery(ctx, claim, failure)
	if err != nil || !result.Attempted {
		return result, err
	}

	switch result.Status {
	case signal.DeliveryDelivered, signal.DeliveryRetrying, signal.DeliveryExhausted:
		q.registry.deliveryOutcomes.WithLabelValues(string(result.Status)).Inc()
	}
	return result, nil
}
