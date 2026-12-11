package postgres

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testStore migrates an isolated PostgreSQL schema and seeds its administrator.
func testStore(t *testing.T) *Store {
	t.Helper()

	url := os.Getenv("ECHO_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set ECHO_TEST_DATABASE_URL to test PostgreSQL")
	}

	ctx := t.Context()
	pool, err := pgxpool.New(ctx, url)
	require.NoError(t, err)

	t.Cleanup(pool.Close)
	schema := pgx.Identifier{"echo_test_" + uuid.NewV7().String()}.Sanitize()
	_, err = pool.Exec(ctx, `
CREATE SCHEMA
`+schema)
	require.NoError(t, err)

	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(), `
DROP SCHEMA
`+schema+`
CASCADE
`)
		require.NoError(t, err)
	})

	cfg, err := pgxpool.ParseConfig(url)
	require.NoError(t, err)

	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = max(cfg.MaxConns, 4)
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)

	t.Cleanup(db.Close)
	s, err := New(
		db,
		"0123456789abcdef0123456789abcdef",
		testIconCatalog(t),
		maintenance.DefaultPolicy(),
		signal.DefaultRetryPolicy(),
	)
	require.NoError(t, err)
	require.NoError(t, s.Migrate(ctx, slog.Default()))
	require.NoError(t, s.CreateInitialAdministrator(ctx, "admin", "hash"))
	return s
}

// createGroup creates a test group and returns its identifier.
func createGroup(t *testing.T, s *Store, name string) string {
	t.Helper()

	id, err := s.CreateGroup(t.Context(), "admin", name)
	require.NoError(t, err)
	return id
}

// scoped builds a context for an actor operating in one group.
func scoped(t *testing.T, actor, id string) context.Context {
	t.Helper()

	return group.WithScope(t.Context(), group.Scope{Actor: actor, GroupID: id})
}

// globalScope builds a context with the actor's global resource scope.
func globalScope(t *testing.T, actor string) context.Context {
	t.Helper()

	return group.WithScope(t.Context(), group.Scope{Actor: actor, Global: true})
}

// createSignal creates a monitored signal for the database test.
func createSignal(
	t *testing.T,
	s *Store,
	ctx context.Context,
	record signal.Record,
) signal.Record {
	t.Helper()

	id, err := s.SaveSignal(ctx, record)
	require.NoError(t, err)

	saved, err := s.Signal(ctx, id)
	require.NoError(t, err)
	return saved
}

// createReceiver creates a destination for the database test.
func createReceiver(
	t *testing.T,
	s *Store,
	ctx context.Context,
	record signal.Receiver,
) signal.ReceiverMetadata {
	t.Helper()

	id, err := s.SaveReceiver(ctx, record)
	require.NoError(t, err)

	metadata, err := s.ReceiverMetadata(ctx, id)
	require.NoError(t, err)
	return metadata
}

func TestStorePolicies(t *testing.T) {
	t.Parallel()

	housekeeping := maintenance.Policy{
		HistoryRetention:      48 * time.Hour,
		NotificationRetention: 72 * time.Hour,
		Interval:              2 * time.Hour,
	}
	retry := signal.RetryPolicy{
		MaxAttempts:  7,
		InitialDelay: 15 * time.Second,
		MaxDelay:     30 * time.Second,
	}
	store, err := New(
		nil,
		"0123456789abcdef0123456789abcdef",
		testIconCatalog(t),
		housekeeping,
		retry,
	)
	require.NoError(t, err)
	require.Equal(t, housekeeping, store.maintenancePolicy)
	require.Equal(t, retry, store.retryPolicy)
}

func TestDatabasePoolConfig(t *testing.T) {
	t.Parallel()
	const url = "postgres://echo:password@localhost:5432/echo?pool_max_conns=8&pool_min_idle_conns=2"
	t.Run("zero limits retain connection URL settings", func(t *testing.T) {
		t.Parallel()
		config, err := databasePoolConfig(url, 0, 0)
		require.NoError(t, err)
		assert.Equal(t, int32(8), config.MaxConns)
		assert.Equal(t, int32(2), config.MinIdleConns)
	})
	t.Run("explicit limits override URL settings", func(t *testing.T) {
		t.Parallel()
		config, err := databasePoolConfig(url, 5, 1)
		require.NoError(t, err)
		assert.Equal(t, int32(5), config.MaxConns)
		assert.Equal(t, int32(1), config.MinIdleConns)
	})
	t.Run("rejects negative maximum", func(t *testing.T) {
		t.Parallel()
		_, err := databasePoolConfig(url, -1, 0)
		require.ErrorContains(t, err, "cannot be negative")
	})
	t.Run("rejects negative minimum", func(t *testing.T) {
		t.Parallel()
		_, err := databasePoolConfig(url, 0, -1)
		require.ErrorContains(t, err, "cannot be negative")
	})
	t.Run("rejects idle connections above maximum", func(t *testing.T) {
		t.Parallel()
		_, err := databasePoolConfig(url, 2, 3)
		require.ErrorContains(t, err, "exceed maximum")
	})
	t.Run("invalid URL does not expose password", func(t *testing.T) {
		t.Parallel()
		_, err := databasePoolConfig("postgres://echo:private-password@localhost:invalid/echo", 0, 0)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "private-password")
	})
}
func TestDeliveryWorkerLimit(t *testing.T) {
	t.Parallel()
	t.Run("reserves two connections", func(t *testing.T) {
		t.Parallel()
		cfg, err := databasePoolConfig("postgres://echo:password@localhost/echo", 6, 0)
		require.NoError(t, err)
		pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
		require.NoError(t, err)
		t.Cleanup(pool.Close)
		store := &Store{db: pool}
		assert.Equal(t, 4, store.DeliveryWorkerLimit(8))
		assert.Equal(t, 2, store.DeliveryWorkerLimit(2))
	})
	t.Run("small pools retain one worker", func(t *testing.T) {
		t.Parallel()
		cfg, err := databasePoolConfig("postgres://echo:password@localhost/echo", 1, 0)
		require.NoError(t, err)
		pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
		require.NoError(t, err)
		t.Cleanup(pool.Close)
		assert.Equal(t, 1, (&Store{db: pool}).DeliveryWorkerLimit(4))
	})
}
func TestStoreInitialize(t *testing.T) {
	t.Parallel()
	t.Run("existing migrated schema initializes without losing data", func(t *testing.T) {
		t.Parallel()
		store := testStore(t)
		id := createGroup(t, store, "Operations")
		require.NoError(t, store.initialize(t.Context(), slog.Default()))
		require.NoError(t, store.PingDatabase(t.Context()))
		g, err := store.Group(t.Context(), "admin", id)
		require.NoError(t, err)
		assert.Equal(t, "Operations", g.Name)
		status, err := store.MaintenanceStatus(t.Context())
		require.NoError(t, err)
		assert.False(t, status.Next.IsZero())
	})
}
