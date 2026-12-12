package metrics

import (
	"context"
	"time"

	"github.com/containeroo/echo/internal/signal"
)

// InstrumentScheduler observes committed deadline processing and elected scheduler leadership.
func (r *Registry) InstrumentScheduler(store signal.SchedulerStore) signal.SchedulerStore {
	if !r.isEnabled() {
		return store
	}
	return &instrumentedScheduler{SchedulerStore: store, registry: r}
}

// instrumentedScheduler observes scheduler persistence operations.
type instrumentedScheduler struct {
	signal.SchedulerStore           // Durable scheduler storage.
	registry              *Registry // Scheduler metrics.
}

// WithSchedulerLeadership sets the leader gauge only while the elected session is running.
func (q *instrumentedScheduler) WithSchedulerLeadership(ctx context.Context, run func(context.Context, <-chan struct{})) error {
	return q.SchedulerStore.WithSchedulerLeadership(ctx, func(leader context.Context, schedule <-chan struct{}) {
		q.registry.workerLeader.Set(1)
		defer q.registry.workerLeader.Set(0)
		run(leader, schedule)
	})
}

// MarkMissing observes deadline processing and counts only signals in a committed transaction.
func (q *instrumentedScheduler) MarkMissing(ctx context.Context) (int, error) {
	start := time.Now()
	count, err := q.SchedulerStore.MarkMissing(ctx)
	q.registry.scheduler.processing.Observe(time.Since(start).Seconds())
	if err == nil {
		q.registry.scheduler.processed.Add(float64(count))
	}
	return count, err
}

// NextSignalDeadline observes the scheduler's deadline lookup separately from metric scrapes.
func (q *instrumentedScheduler) NextSignalDeadline(ctx context.Context) (time.Time, error) {
	start := time.Now()
	deadline, err := q.SchedulerStore.NextSignalDeadline(ctx)
	q.registry.scheduler.deadline.Observe(time.Since(start).Seconds())
	return deadline, err
}

// InstrumentDelivery observes committed delivery operations.
func (r *Registry) InstrumentDelivery(store signal.DeliveryStore) signal.DeliveryStore {
	if !r.isEnabled() {
		return store
	}
	return &instrumentedDelivery{DeliveryStore: store, registry: r}
}

// instrumentedDelivery observes committed delivery attempts and lease recoveries.
type instrumentedDelivery struct {
	signal.DeliveryStore           // Durable delivery storage.
	registry             *Registry // Delivery metrics.
}

// ClaimDelivery counts recovery only after a replacement lease has committed.
func (q *instrumentedDelivery) ClaimDelivery(ctx context.Context) (*signal.DeliveryClaim, error) {
	claim, err := q.DeliveryStore.ClaimDelivery(ctx)
	if err == nil && claim != nil && claim.Recovered {
		q.registry.leaseRecoveries.Inc()
	}
	return claim, err
}

// CompleteDelivery counts committed attempt outcomes, excluding stale acknowledgements and storage failures.
func (q *instrumentedDelivery) CompleteDelivery(ctx context.Context, claim *signal.DeliveryClaim, failure error) (signal.DeliveryResult, error) {
	result, err := q.DeliveryStore.CompleteDelivery(ctx, claim, failure)
	if err != nil || !result.Attempted {
		return result, err
	}

	switch result.Status {
	case signal.DeliveryDelivered, signal.DeliveryRetrying, signal.DeliveryExhausted:
		q.registry.deliveryOutcomes.WithLabelValues(string(result.Status)).Inc()
	}
	return result, nil
}
