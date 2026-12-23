package fixture

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/postgres"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedDemo(t *testing.T) {
	t.Parallel()

	t.Run("creates real history and preserves existing accounts on repeat", func(t *testing.T) {
		t.Parallel()
		s, db := testStore(t)
		ctx := t.Context()

		groupID, err := s.CreateGroup(ctx, "admin", "Existing group")
		require.NoError(t, err)

		hash, err := s.LookupCredential(ctx, "admin")
		require.NoError(t, err)

		created, err := Seed(ctx, s, demoOptions())
		require.NoError(t, err)
		require.True(t, created)

		var backupID string
		require.NoError(t, db.QueryRow(ctx, `SELECT id FROM signals WHERE ping_alias = 'database-backup'`).Scan(&backupID))
		var backupGroup string
		require.NoError(t, db.QueryRow(ctx, `SELECT group_id FROM signals WHERE id = $1`, backupID).Scan(&backupGroup))

		backup, err := s.Signal(group.WithScope(ctx, group.Scope{Actor: "admin", GroupID: backupGroup}), backupID)
		require.NoError(t, err)
		assert.Equal(t, signal.Active, backup.Status)
		assert.True(t, backup.RuntimeDegraded)

		var runs, anomalies, failures int
		require.NoError(t, db.QueryRow(ctx, `
SELECT count(*), count(*) FILTER (WHERE runtime_anomaly), count(*) FILTER (WHERE outcome = 'failed')
FROM signal_runs WHERE signal_id = $1
`, backupID).Scan(&runs, &anomalies, &failures))
		assert.Equal(t, 17, runs)
		assert.Equal(t, 3, anomalies)
		assert.Equal(t, 1, failures)

		const expectedPings = int(24*time.Hour/(5*time.Minute)) + 1 // Include both ends of the day.
		assertClusterHealthPings(t, db, expectedPings)

		var degraded int
		require.NoError(t, db.QueryRow(ctx, `
SELECT count(*) FROM signal_events WHERE signal_id = $1 AND kind = 'runtime_degraded'
`, backupID).Scan(&degraded))
		assert.Equal(t, 1, degraded)

		created, err = Seed(ctx, s, demoOptions())
		require.NoError(t, err)
		assert.False(t, created)
		assertClusterHealthPings(t, db, expectedPings)

		var totalRuns, groups, signals, receivers int
		require.NoError(t, db.QueryRow(ctx, `
SELECT (SELECT count(*) FROM signal_runs WHERE signal_id = $1),
    (SELECT count(*) FROM groups), (SELECT count(*) FROM signals), (SELECT count(*) FROM receivers)
`, backupID).Scan(&totalRuns, &groups, &signals, &receivers))
		assert.Equal(t, 17, totalRuns)
		assert.Equal(t, 3, groups)
		assert.Equal(t, 6, signals)
		assert.Equal(t, 3, receivers)

		original, err := s.Group(ctx, "admin", groupID)
		require.NoError(t, err)
		assert.Equal(t, "Existing group", original.Name)

		currentHash, err := s.LookupCredential(ctx, "admin")
		require.NoError(t, err)
		assert.Equal(t, hash, currentHash)
	})

	t.Run("rejects collisions without modifying existing data", func(t *testing.T) {
		t.Parallel()
		s, db := testStore(t)
		ctx := t.Context()

		_, err := s.CreateGroup(ctx, "admin", "Demo Infrastructure")
		require.NoError(t, err)

		created, err := Seed(ctx, s, demoOptions())
		require.ErrorContains(t, err, "conflicting")
		assert.False(t, created)
		var groups, signals int
		require.NoError(t, db.QueryRow(ctx, `SELECT (SELECT count(*) FROM groups), (SELECT count(*) FROM signals)`).Scan(&groups, &signals))
		assert.Equal(t, 1, groups)
		assert.Zero(t, signals)
	})
}

// assertClusterHealthPings counts individual pings in the same view as the activity page.
func assertClusterHealthPings(t *testing.T, db *pgxpool.Pool, want int) {
	t.Helper()

	var pings int
	err := db.QueryRow(t.Context(), `
SELECT count(*)
FROM signal_activity a
JOIN signals s ON s.id = a.signal_id
WHERE s.ping_alias = 'cluster-health' AND a.kind = 'ping'
`).Scan(&pings)
	require.NoError(t, err)
	assert.Equal(t, want, pings)
}

// demoOptions selects the original direct demo data and harmless destination.
func demoOptions() Options {
	return Options{
		Profile:     Demo,
		GroupPrefix: "Demo ",
		Receiver:    signal.ReceiverSettings{URL: "http://127.0.0.1:8081/healthz", Method: "GET"},
	}
}

// testStore creates a disposable migrated schema, never modifies the caller's tables.
func testStore(t *testing.T) (*postgres.Store, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("ECHO_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set ECHO_TEST_DATABASE_URL to test PostgreSQL")
	}

	pool, err := pgxpool.New(t.Context(), url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	schema := pgx.Identifier{"echo_fixture_" + uuid.NewV7().String()}.Sanitize()

	_, err = pool.Exec(t.Context(), "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		require.NoError(t, err)
	})

	cfg, err := pgxpool.ParseConfig(url)
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema

	db, err := pgxpool.NewWithConfig(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(db.Close)

	catalog, err := icon.Load("")
	require.NoError(t, err)

	store, err := postgres.New(db, "0123456789abcdef0123456789abcdef", catalog, maintenance.DefaultPolicy(), signal.DefaultRetryPolicy())
	require.NoError(t, err)
	require.NoError(t, store.Migrate(t.Context(), slog.Default()))
	require.NoError(t, store.CreateInitialAdministrator(t.Context(), "admin", "hash"))
	return store, db
}

func TestProfiles(t *testing.T) {
	t.Parallel()
	t.Run("minimal keeps execution configuration disabled", func(t *testing.T) {
		t.Parallel()

		d, err := loadDefinitions(Minimal)
		require.NoError(t, err)
		require.Len(t, d.Signals, 6)
		for _, def := range d.Signals {
			assert.Empty(t, def.Spec.Execution.MaxRuntime)
			assert.Zero(t, def.Spec.Execution.DegradationPercent)
		}
	})
	t.Run("large adds unique example aliases", func(t *testing.T) {
		t.Parallel()

		d, err := loadDefinitions(Large)
		require.NoError(t, err)
		require.Len(t, d.Signals, 46)
		aliases := make(map[string]bool)
		for _, def := range d.Signals {
			assert.False(t, aliases[def.Spec.PingAlias])
			aliases[def.Spec.PingAlias] = true
		}
	})
}
