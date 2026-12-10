package postgres

import (
	"log/slog"
	"testing"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/signal"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigrate(t *testing.T) {
	t.Parallel()

	t.Run("upgrade backfills existing groups", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		// Recreate the pre-slug schema inside this test's disposable schema only.
		_, err := s.db.Exec(ctx, `ALTER TABLE groups DROP COLUMN slug;
DELETE FROM echo_schema_migrations WHERE version = 5;
INSERT INTO groups (id, name) VALUES
 ('00000000-0000-0000-0000-000000000001', 'HQ'),
 ('00000000-0000-0000-0000-000000000002', 'hq'),
 ('00000000-0000-0000-0000-000000000003', '🌍');`)
		require.NoError(t, err)
		require.NoError(t, s.Migrate(ctx, slog.Default()))
		first, err := s.GroupByPath(ctx, "admin", "hq")
		require.NoError(t, err)
		assert.Equal(t, "00000000-0000-0000-0000-000000000001", first.ID)
		second, err := s.GroupByPath(ctx, "admin", "hq-2")
		require.NoError(t, err)
		assert.Equal(t, "00000000-0000-0000-0000-000000000002", second.ID)
		fallback, err := s.GroupByPath(ctx, "admin", "group")
		require.NoError(t, err)
		assert.Equal(t, "00000000-0000-0000-0000-000000000003", fallback.ID)
		require.NoError(t, s.Migrate(ctx, slog.Default()))
	})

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
		_, err := s.db.Exec(ctx, `
UPDATE echo_schema_migrations
SET name = '001_initial.sql'
WHERE version = 1
`)
		require.NoError(t, err)

		migrateErr := s.Migrate(ctx, slog.Default())
		assert.ErrorContains(t, migrateErr, "database records \"001_initial.sql\", expected \"001_baseline.sql\"")

		var name string
		err = s.db.QueryRow(ctx, `
SELECT name
FROM echo_schema_migrations
WHERE version = 1
`).Scan(&name)
		require.NoError(t, err)
		assert.Equal(t, "001_initial.sql", name)
	})
}

func TestLoadMigrations(t *testing.T) {
	t.Parallel()

	migrations, err := loadMigrations(migrationFiles)
	require.NoError(t, err)
	require.NotEmpty(t, migrations)

	assert.Equal(t, int64(1), migrations[0].version)
	assert.Equal(t, "001_baseline.sql", migrations[0].name)
}
