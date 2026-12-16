package stack

import (
	"testing"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoles(t *testing.T) {
	t.Parallel()

	t.Run("combined", func(t *testing.T) {
		t.Parallel()

		settings := config.Harness{
			Layout:   "combined",
			Replicas: 2,
		}
		stack := New(settings, t.TempDir())

		assert.Equal(t, "server,ingestion,scheduler,dispatcher,maintenance", stack.role(1))
		assert.Equal(t, stack.role(1), stack.role(2))
	})

	t.Run("split", func(t *testing.T) {
		t.Parallel()

		settings := config.Harness{
			Layout:   "split",
			Replicas: 6,
		}
		stack := New(settings, t.TempDir())

		for replica := 1; replica <= 4; replica++ {
			assert.Equal(t, "ingestion", stack.role(replica))
		}

		assert.Equal(t, "server", stack.role(5))
		assert.Equal(t, "scheduler,dispatcher,maintenance", stack.role(6))
	})
}

func TestReplicaArguments(t *testing.T) {
	t.Parallel()

	settings := config.Harness{
		Layout:             "split",
		Replicas:           3,
		Connections:        12,
		BatchSize:          64,
		BatchDelay:         2 * time.Millisecond,
		Workers:            2,
		QueueSize:          4096,
		SchedulerBatchSize: 256,
	}
	stack := New(settings, t.TempDir())
	args := stack.replicaArguments("app", stack.role(1), "test-token", "test-key", false)

	require.NotEmpty(t, args)
	assert.Contains(t, args, "ECHO__DATABASE_MAX_CONNS=4")
	assert.Contains(t, args, "ECHO__INGESTION_BATCH_DELAY=2ms")
	assert.Contains(t, args, "ECHO__ROLES=ingestion")
	assert.NotContains(t, args, "127.0.0.1::6060")
	assert.Equal(t, stack.image, args[len(args)-1])
}
