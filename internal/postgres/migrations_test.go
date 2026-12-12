package postgres

import (
	"log/slog"
	"testing"
	"time"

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

	t.Run("resource revisions preserve existing managed resources", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := t.Context()
		cfg := resourceConfiguration()
		result, err := s.ReconcileConfiguration(ctx, cfg)
		require.NoError(t, err)
		assert.Equal(t, 4, result.Created)

		// Recreate the schema before migration 014 without changing ownership or fingerprints.
		_, err = s.db.Exec(ctx, `
ALTER TABLE groups DROP COLUMN config_revision;
ALTER TABLE secrets DROP COLUMN config_revision;
ALTER TABLE receivers DROP COLUMN config_revision;
ALTER TABLE signals DROP COLUMN config_revision;
CREATE TABLE configuration_revision (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    revision bigint NOT NULL CHECK (revision > 0),
    digest bytea NOT NULL
);
INSERT INTO configuration_revision (revision, digest) VALUES (7, decode('00', 'hex'));
DELETE FROM echo_schema_migrations WHERE version = 14;
`)
		require.NoError(t, err)
		require.NoError(t, s.Migrate(ctx, slog.Default()))
		result, err = s.ReconcileConfiguration(ctx, cfg)
		require.NoError(t, err)
		assert.Equal(t, 4, result.Unchanged)

		var oldTable *string
		require.NoError(t, s.db.QueryRow(ctx, `SELECT to_regclass('configuration_revision')::text`).Scan(&oldTable))
		assert.Nil(t, oldTable)
		var revision *int64
		require.NoError(t, s.db.QueryRow(ctx, `SELECT config_revision FROM groups WHERE config_key='infra'`).Scan(&revision))
		assert.Nil(t, revision)
		createGroup(t, s, "Unmanaged group")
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

func TestNotificationSnapshotMigration(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Snapshot migration"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: 60 * time.Second})
	r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: "webhook"})
	_, err := s.db.Exec(ctx, `
WITH event AS (
    INSERT INTO signal_events (signal_id, kind, occurred_at)
    VALUES ($1, 'missing', now())
    RETURNING id
)
INSERT INTO deliveries (event_id, receiver_id)
SELECT id, $2 FROM event
`, m.ID, r.ID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `DELETE FROM echo_schema_migrations WHERE version = 19`)
	require.NoError(t, err)
	assert.ErrorContains(t, s.Migrate(ctx, slog.Default()), "obsolete notification snapshots")

	_, err = s.db.Exec(ctx, `
UPDATE signal_events
SET schedule_every_ns = 60000000000, schedule_grace_ns = 0,
    schedule_cron = '', schedule_timezone = 'UTC'
WHERE signal_id = $1 AND kind = 'missing'
`, m.ID)
	require.NoError(t, err)
	require.NoError(t, s.Migrate(ctx, slog.Default()))
}
