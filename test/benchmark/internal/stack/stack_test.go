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

		assert.Equal(t, replicaRole("server,ingestion,scheduler,dispatcher,maintenance"), stack.role(1))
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
			assert.Equal(t, replicaRole("ingestion"), stack.role(replica))
		}

		assert.Equal(t, replicaRole("server"), stack.role(5))
		assert.Equal(t, replicaRole("scheduler,dispatcher,maintenance"), stack.role(6))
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

// TestPostgresArguments verifies default handling and ordered extension settings.
func TestPostgresArguments(t *testing.T) {
	t.Parallel()

	t.Run("unset options preserve server defaults", func(t *testing.T) {
		t.Parallel()

		stack := New(config.Harness{}, t.TempDir())

		assert.Empty(t, stack.postgresArguments())
	})

	t.Run("database tuning overrides", func(t *testing.T) {
		t.Parallel()
		stack := New(config.Harness{SharedBuffers: "512MB", WALBuffers: "16MB", MaxConnections: "150"}, t.TempDir())
		assert.Equal(t, []string{"-c", "shared_buffers=512MB", "-c", "wal_buffers=16MB", "-c", "max_connections=150"}, stack.postgresArguments())
	})

	t.Run("explicit off is preserved", func(t *testing.T) {
		t.Parallel()

		settings := config.Harness{
			WALCompression: config.WALCompressionOff,
			Checkpoint:     "15min",
		}
		stack := New(settings, t.TempDir())

		assert.Equal(t, []string{
			"-c", "wal_compression=off",
			"-c", "checkpoint_timeout=15min",
		}, stack.postgresArguments())
	})

	t.Run("diagnostics and explain share one preload list", func(t *testing.T) {
		t.Parallel()

		settings := config.Harness{
			MaxWAL:      "16GB",
			Diagnostics: true,
			Explain:     true,
			ExplainRate: 0.001,
		}
		stack := New(settings, t.TempDir())

		assert.Equal(t, []string{
			"-c", "max_wal_size=16GB",
			"-c", "track_wal_io_timing=on",
			"-c", "auto_explain.log_min_duration=0",
			"-c", "auto_explain.log_analyze=on",
			"-c", "auto_explain.log_buffers=on",
			"-c", "auto_explain.log_timing=off",
			"-c", "auto_explain.sample_rate=0.001",
			"-c", "auto_explain.log_parameter_max_length=0",
			"-c", "log_autovacuum_min_duration=0",
			"-c", "shared_preload_libraries=pg_stat_statements,auto_explain",
		}, stack.postgresArguments())
	})
}
