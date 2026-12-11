package metrics

import (
	"context"
	"errors"
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// leadershipFixture supplies an elected or unelected session for the worker adapter.
type leadershipFixture struct {
	// Queue provides unused persistence operations.
	signal.Queue
	// elected controls whether a leadership callback is invoked.
	elected bool
}

// WithWorkerLeadership invokes the callback only when this fixture is elected.
func (f *leadershipFixture) WithWorkerLeadership(ctx context.Context, run func(context.Context, <-chan struct{}, <-chan struct{})) error {
	if f.elected {
		run(ctx, nil, nil)
	}
	return nil
}

func TestInstrumentQueue(t *testing.T) {
	t.Parallel()

	t.Run("gauge follows elected session lifetime", func(t *testing.T) {
		t.Parallel()

		r := NewRegistry(true, "test", nil)
		queue := r.InstrumentQueue(&leadershipFixture{elected: true})

		assert.Contains(t, scrape(t, r), "echo_worker_leader 0")

		withWorkerLeadershipErr := queue.WithWorkerLeadership(t.Context(), func(context.Context, <-chan struct{}, <-chan struct{}) {
			assert.Contains(t, scrape(t, r), "echo_worker_leader 1")
		})
		require.NoError(t, withWorkerLeadershipErr)
		assert.Contains(t, scrape(t, r), "echo_worker_leader 0")
	})

	t.Run("disabled instrumentation preserves the original queue", func(t *testing.T) {
		t.Parallel()

		original := &leadershipFixture{}
		actual := NewRegistry(false, "test", nil).InstrumentQueue(original)
		assert.Same(t, original, actual)
	})
}

// deliveryMetricsFixture supplies claim and completion results without external I/O.
type deliveryMetricsFixture struct {
	// Queue provides unused worker operations.
	signal.Queue
	// claim supplies the next lease returned by the queue.
	claim *signal.DeliveryClaim
	// result supplies the committed attempt result.
	result signal.DeliveryResult
	// err simulates a failed storage operation.
	err error
}

// ClaimDelivery returns the configured lease or error.
func (f *deliveryMetricsFixture) ClaimDelivery(context.Context) (*signal.DeliveryClaim, error) {
	return f.claim, f.err
}

// CompleteDelivery returns the configured attempt result or error.
func (f *deliveryMetricsFixture) CompleteDelivery(context.Context, *signal.DeliveryClaim, error) (signal.DeliveryResult, error) {
	return f.result, f.err
}

func TestInstrumentDeliveryQueue(t *testing.T) {
	t.Parallel()

	t.Run("counts committed lease recoveries only", func(t *testing.T) {
		t.Parallel()
		r := NewRegistry(true, "test", nil)
		fixture := &deliveryMetricsFixture{}
		queue := r.InstrumentQueue(fixture)

		_, err := queue.ClaimDelivery(t.Context())
		require.NoError(t, err)
		fixture.claim = &signal.DeliveryClaim{}
		_, err = queue.ClaimDelivery(t.Context())
		require.NoError(t, err)
		assert.Contains(t, scrape(t, r), "echo_delivery_lease_recoveries_total 0")

		fixture.claim.Recovered = true
		claim, err := queue.ClaimDelivery(t.Context())
		require.NoError(t, err)
		assert.Same(t, fixture.claim, claim)
		fixture.err = errors.New("storage failure")
		_, err = queue.ClaimDelivery(t.Context())
		require.ErrorIs(t, err, fixture.err)
		assert.Contains(t, scrape(t, r), "echo_delivery_lease_recoveries_total 1")
	})

	t.Run("counts committed outcomes even when preparation failed", func(t *testing.T) {
		t.Parallel()
		r := NewRegistry(true, "test", nil)
		fixture := &deliveryMetricsFixture{}
		queue := r.InstrumentQueue(fixture)
		failure := errors.New("credential unavailable")
		claim := &signal.DeliveryClaim{PreparationError: failure}

		fixture.result = signal.DeliveryResult{Attempted: true, Status: signal.DeliveryRetrying, Failure: failure}
		result, err := queue.CompleteDelivery(t.Context(), claim, failure)
		require.NoError(t, err)
		assert.Equal(t, fixture.result, result)
		fixture.result.Status = signal.DeliveryExhausted
		_, err = queue.CompleteDelivery(t.Context(), claim, failure)
		require.NoError(t, err)
		fixture.result = signal.DeliveryResult{Attempted: true, Status: signal.DeliveryDelivered}
		_, err = queue.CompleteDelivery(t.Context(), claim, nil)
		require.NoError(t, err)

		output := scrape(t, r)
		assert.Contains(t, output, `echo_delivery_outcomes_total{status="retrying"} 1`)
		assert.Contains(t, output, `echo_delivery_outcomes_total{status="exhausted"} 1`)
		assert.Contains(t, output, `echo_delivery_outcomes_total{status="delivered"} 1`)
	})

	t.Run("ignores stale acknowledgements storage failures and invalid statuses", func(t *testing.T) {
		t.Parallel()
		r := NewRegistry(true, "test", nil)
		fixture := &deliveryMetricsFixture{result: signal.DeliveryResult{Status: signal.DeliveryDelivered}}
		queue := r.InstrumentQueue(fixture)
		claim := &signal.DeliveryClaim{}

		_, err := queue.CompleteDelivery(t.Context(), claim, nil)
		require.NoError(t, err)
		fixture.result.Attempted = true
		fixture.err = errors.New("storage failure")
		_, err = queue.CompleteDelivery(t.Context(), claim, nil)
		require.ErrorIs(t, err, fixture.err)
		fixture.err = nil
		fixture.result.Status = signal.DeliveryStatus("private-id")
		_, err = queue.CompleteDelivery(t.Context(), claim, nil)
		require.NoError(t, err)

		output := scrape(t, r)
		assert.Contains(t, output, `echo_delivery_outcomes_total{status="delivered"} 0`)
		assert.Contains(t, output, `echo_delivery_outcomes_total{status="retrying"} 0`)
		assert.Contains(t, output, `echo_delivery_outcomes_total{status="exhausted"} 0`)
		assert.NotContains(t, output, "private-id")
	})
}
