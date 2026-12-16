package postgres

import (
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedDemo(t *testing.T) {
	t.Parallel()

	t.Run("creates real history and preserves existing accounts on repeat", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := t.Context()
		groupID := createGroup(t, s, "Existing group")
		hash, err := s.LookupCredential(ctx, "admin")
		require.NoError(t, err)
		created, err := s.SeedDemo(ctx, "http://127.0.0.1:8081/healthz", "GET")
		require.NoError(t, err)
		require.True(t, created)

		var backupID string
		require.NoError(t, s.db.QueryRow(ctx, `SELECT id FROM signals WHERE ping_alias = 'database-backup'`).Scan(&backupID))
		var backupGroup string
		require.NoError(t, s.db.QueryRow(ctx, `SELECT group_id FROM signals WHERE id = $1`, backupID).Scan(&backupGroup))
		backup, err := s.Signal(scoped(t, "admin", backupGroup), backupID)
		require.NoError(t, err)
		assert.Equal(t, signal.Active, backup.Status)
		assert.True(t, backup.RuntimeDegraded)

		var runs, anomalies, failures int
		require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*), count(*) FILTER (WHERE runtime_anomaly), count(*) FILTER (WHERE outcome = 'failed')
FROM signal_runs WHERE signal_id = $1
`, backupID).Scan(&runs, &anomalies, &failures))
		assert.Equal(t, 17, runs)
		assert.Equal(t, 3, anomalies)
		assert.Equal(t, 1, failures)
		var pings int
		require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*) FROM signal_events e JOIN signals s ON s.id = e.signal_id
WHERE s.ping_alias = 'cluster-health' AND e.kind = 'ping'
`).Scan(&pings))
		assert.Equal(t, 289, pings)
		var degraded int
		require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*) FROM signal_events WHERE signal_id = $1 AND kind = 'runtime_degraded'
`, backupID).Scan(&degraded))
		assert.Equal(t, 1, degraded)

		created, err = s.SeedDemo(ctx, "http://127.0.0.1:8081/healthz", "GET")
		require.NoError(t, err)
		assert.False(t, created)
		var totalRuns, groups, signals, receivers int
		require.NoError(t, s.db.QueryRow(ctx, `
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
		s := testStore(t)
		ctx := t.Context()
		createGroup(t, s, demoInfrastructureName)
		created, err := s.SeedDemo(ctx, "http://127.0.0.1:8081/healthz", "GET")
		require.ErrorContains(t, err, "conflicting")
		assert.False(t, created)
		var groups, signals int
		require.NoError(t, s.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM groups), (SELECT count(*) FROM signals)`).Scan(&groups, &signals))
		assert.Equal(t, 1, groups)
		assert.Zero(t, signals)
	})
}
