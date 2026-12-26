package postgres

import (
	"context"
	"io/fs"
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
	return testStoreWithMigrations(t, migrationFiles)
}

// testStoreWithMigrations creates an isolated store at a specified schema version.
func testStoreWithMigrations(t *testing.T, source fs.FS) *Store {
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
	require.NoError(t, s.migrate(ctx, slog.New(slog.NewTextHandler(t.Output(), nil)), source))
	require.NoError(t, s.CreateInitialAdministrator(ctx, "admin", "hash"))
	return s
}

// migrationsThrough returns the real embedded migrations up to the selected version.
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

// replacementRequest carries editable settings and mutes into a test update.
func replacementRequest(record signal.Record) signal.SaveRequest {
	return signal.SaveRequest{ID: record.ID, Settings: record.Settings, DisabledReceivers: record.DisabledReceivers}
}

// createSignal saves a test signal and reads its persisted state.
func createSignal(
	t *testing.T,
	s *Store,
	ctx context.Context,
	record signal.SaveRequest,
) signal.Record {
	t.Helper()

	id, err := s.SaveSignal(ctx, record)
	require.NoError(t, err)

	saved, err := s.Signal(ctx, id)
	require.NoError(t, err)
	return saved
}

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

	t.Run("opening storage leaves maintenance schedules unchanged", func(t *testing.T) {
		t.Parallel()

		store := testStore(t)
		ctx := t.Context()

		var general, ping time.Time
		err := store.db.QueryRow(ctx, `
UPDATE maintenance_status
SET next_run = now() + interval '2 hours',
    next_ping_run = now() + interval '30 seconds',
    ping_delay_seconds = 32
WHERE singleton
RETURNING next_run, next_ping_run
`).Scan(&general, &ping)
		require.NoError(t, err)

		// Simulate a non-maintenance process using a different local retention configuration.
		store.maintenancePolicy.PingHistoryLimit = 0
		require.NoError(t, store.initialize(ctx, slog.Default()))

		var actualGeneral, actualPing time.Time
		var delay int
		err = store.db.QueryRow(ctx, `
SELECT next_run, next_ping_run, ping_delay_seconds
FROM maintenance_status
WHERE singleton
`).Scan(&actualGeneral, &actualPing, &delay)
		require.NoError(t, err)
		assert.Equal(t, general, actualGeneral)
		assert.Equal(t, ping, actualPing)
		assert.Equal(t, 32, delay)
	})
}
