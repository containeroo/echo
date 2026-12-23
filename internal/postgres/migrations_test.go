package postgres

import (
	"fmt"
	"log/slog"
	"testing"
	"testing/fstest"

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
