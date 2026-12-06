package metrics

import (
	"context"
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
