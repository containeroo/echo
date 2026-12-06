package metrics

import (
	"context"

	"github.com/containeroo/echo/internal/signal"
)

// InstrumentQueue tracks the lifetime of the elected worker leadership session.
func (r *Registry) InstrumentQueue(queue signal.Queue) signal.Queue {
	if !r.isEnabled() {
		return queue
	}
	return &instrumentedQueue{Queue: queue, registry: r}
}

// instrumentedQueue forwards storage operations and observes leadership only.
type instrumentedQueue struct {
	// Queue supplies durable scheduling and notification operations.
	signal.Queue
	// registry owns the worker leadership gauge.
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
