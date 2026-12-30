package postgres

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os/exec"
	"testing"
	"testing/fstest"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/signal"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigrate(t *testing.T) {
	t.Parallel()

	t.Run("fresh schema is idempotent and bound to the encryption key", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		require.NoError(t, s.Migrate(t.Context(), slog.Default()))

		other, err := New(
			s.db,
			"abcdef0123456789abcdef0123456789",
			testIconCatalog(t),
			maintenance.DefaultPolicy(),
			signal.DefaultRetryPolicy(),
		)
		require.NoError(t, err)

		migrateErr := other.Migrate(t.Context(), slog.Default())
		assert.ErrorContains(t, migrateErr, "does not match")
	})

	t.Run("rejects an earlier schema with the same migration version", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		migrations, err := loadMigrations(migrationFiles)
		require.NoError(t, err)
		first := migrations[0]
		_, err = s.db.Exec(ctx, `
UPDATE echo_schema_migrations
SET name = '001_initial.sql'
WHERE version = $1
`, first.version)
		require.NoError(t, err)

		migrateErr := s.Migrate(ctx, slog.Default())
		assert.ErrorContains(t, migrateErr, "database records")

		var name string
		err = s.db.QueryRow(ctx, `
SELECT name
FROM echo_schema_migrations
WHERE version = $1
`, first.version).Scan(&name)
		require.NoError(t, err)
		assert.Equal(t, "001_initial.sql", name)
	})
}

func TestLoadMigrations(t *testing.T) {
	t.Parallel()

	migrations, err := loadMigrations(migrationFiles)
	require.NoError(t, err)
	require.NotEmpty(t, migrations)

	assert.Equal(t, migrations[0].version-1, migrations[0].replacesThrough)
}

func TestBaselineAdoption(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := t.Context()
	migrations, err := loadMigrations(migrationFiles)
	require.NoError(t, err)
	latest := migrations[len(migrations)-1].version
	id := createGroup(t, s, "Preserved")
	name := fmt.Sprintf("%04d_baseline.sql", latest+1)
	source := fstest.MapFS{"migrations/" + name: {Data: []byte(fmt.Sprintf("-- echo:replaces-through=%d\nSELECT 1/0;", latest))}}
	require.NoError(t, s.migrate(ctx, slog.Default(), source))
	require.NoError(t, s.migrate(ctx, slog.Default(), source))
	group, err := s.Group(ctx, "admin", id)
	require.NoError(t, err)
	assert.Equal(t, "Preserved", group.Name)
	require.ErrorContains(t, s.Migrate(ctx, slog.Default()), "newer than this binary")
}

// releaseMigrations reads the SQL shipped in a local release tag.
func releaseMigrations(t *testing.T, tag string) fs.FS {
	t.Helper()
	ref := "refs/tags/" + tag
	err := exec.CommandContext(t.Context(), "git", "show-ref", "--verify", "--quiet", ref).Run()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			t.Skipf("release fixture requires local tag %s", tag)
		}
		require.NoError(t, err)
	}

	data, err := exec.CommandContext(t.Context(), "git", "archive", "--format=zip", ref, "migrations").Output()
	require.NoError(t, err, "archive migrations from %s", tag)

	source, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	return source
}

func TestBaselineUpgradePath(t *testing.T) {
	t.Parallel()

	beforeDegradation, err := loadMigrations(releaseMigrations(t, "v0.23.0"))
	require.NoError(t, err)
	previous, err := loadMigrations(releaseMigrations(t, "v0.34.1"))
	require.NoError(t, err)
	bridge, err := loadMigrations(releaseMigrations(t, "v0.36.1"))
	require.NoError(t, err)
	current, err := loadMigrations(migrationFiles)
	require.NoError(t, err)

	require.Len(t, beforeDegradation, 3)
	require.GreaterOrEqual(t, len(previous), len(beforeDegradation))
	assert.Equal(t, beforeDegradation, previous[:len(beforeDegradation)])
	require.Len(t, bridge, len(previous)+1)
	assert.Equal(t, previous, bridge[:len(previous)])
	assert.Equal(t, current[0].replacesThrough, bridge[len(bridge)-1].version)
	assert.ErrorContains(t, baselineUpgradeError(previous[len(previous)-1].version, current[0]), "v0.36.1")
}

func TestUpgradeFromVersion15(t *testing.T) {
	t.Parallel()
	previous := releaseMigrations(t, "v0.34.1")
	bridge := releaseMigrations(t, "v0.36.1")
	s := testStoreWithMigrations(t, previous)
	ctx := t.Context()
	id := createGroup(t, s, "Preserved")
	require.ErrorContains(t, s.Migrate(ctx, slog.Default()), "v0.36.1")
	require.NoError(t, s.migrate(ctx, slog.Default(), bridge))
	require.NoError(t, s.Migrate(ctx, slog.Default()))
	group, err := s.Group(ctx, "admin", id)
	require.NoError(t, err)
	assert.Equal(t, "Preserved", group.Name)
}

func TestMigratePingHistory(t *testing.T) {
	t.Parallel()
	previous := fstest.MapFS{}
	migrations, err := loadMigrations(migrationFiles)
	require.NoError(t, err)
	for _, m := range migrations {
		if m.version < 20 {
			previous["migrations/"+m.name] = &fstest.MapFile{Data: []byte(m.sql)}
		}
	}

	t.Run("expand a wrapped ring and restart", func(t *testing.T) {
		t.Parallel()
		s := testStoreWithMigrations(t, previous)
		ctx := scoped(t, "admin", createGroup(t, s, "Ring"))
		m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
		_, err := s.db.Exec(ctx, "UPDATE maintenance_status SET ping_capacity=1000, ping_revision=0 WHERE singleton")
		require.NoError(t, err)
		at := time.Now().UTC()
		writeTiedPings(t, s, ctx, m.ID, at, 1017)
		ids := func() []int64 {
			var result []int64
			require.NoError(t, s.db.QueryRow(ctx, "SELECT array_agg(id ORDER BY id) FROM signal_activity WHERE kind='ping'").Scan(&result))
			return result
		}
		before := ids()
		require.Len(t, before, 1000)

		require.NoError(t, s.Migrate(ctx, slog.Default()))
		require.Equal(t, before, ids())
		for range 2 {
			s.maintenancePolicy = maintenance.DefaultPolicy()
			require.NoError(t, s.InitializeMaintenance(ctx))
			assert.Equal(t, 2000, s.PingHistoryLimit())
			assert.Equal(t, 1, s.maintenancePolicy.PingHistoryRevision)
		}
		writeTiedPings(t, s, ctx, m.ID, at.Add(time.Second), 1000)
		after := ids()
		require.Len(t, after, 2000)
		assert.Equal(t, before, after[:1000])
	})

	t.Run("preserve custom policies", func(t *testing.T) {
		t.Parallel()
		for _, pair := range [][2]int{{500, 0}, {1000, 3}} {
			s := testStoreWithMigrations(t, previous)
			ctx := t.Context()
			_, err := s.db.Exec(ctx, "UPDATE maintenance_status SET ping_capacity=$1, ping_revision=$2 WHERE singleton", pair[0], pair[1])
			require.NoError(t, err)
			require.NoError(t, s.Migrate(ctx, slog.Default()))
			require.NoError(t, s.LoadPingHistoryPolicy(ctx))
			assert.Equal(t, pair[0], s.PingHistoryLimit())
			assert.Equal(t, pair[1], s.maintenancePolicy.PingHistoryRevision)
		}
	})
}
