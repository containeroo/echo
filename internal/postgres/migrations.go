package postgres

import (
	"cmp"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// migrationLockID identifies the database migration advisory lock.
const migrationLockID int64 = 748403197615

// migrationFiles contains the database schema and subsequent upgrades.
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

// migration describes one schema change.
type migration struct {
	// version orders and identifies the migration.
	version int64
	// replacesThrough identifies the last revision consolidated by a baseline.
	replacesThrough int64
	// name identifies the source file.
	name string
	// sql contains the migration statements.
	sql string
}

// loadMigrations validates and orders the embedded migration files.
func loadMigrations(source fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(source, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}

	migrations := make([]migration, 0, len(entries))
	for _, entry := range entries {
		if !isMigrationFile(entry) {
			continue
		}

		m, err := readMigration(source, entry.Name())
		if err != nil {
			return nil, err
		}

		migrations = append(migrations, m)
	}

	if len(migrations) == 0 {
		return nil, errors.New("no database migrations found")
	}

	slices.SortFunc(migrations, func(a, b migration) int {
		return cmp.Compare(a.version, b.version)
	})

	for index := 1; index < len(migrations); index++ {
		if migrations[index].replacesThrough != 0 || migrations[index].version != migrations[index-1].version+1 {
			return nil, fmt.Errorf("invalid migration sequence at %q", migrations[index].name)
		}
	}

	if migrations[0].version != 1 && migrations[0].replacesThrough == 0 {
		return nil, errors.New("migration lineage must start at version 1 or a baseline")
	}
	return migrations, nil
}

// readMigration reads and validates one migration file.
func readMigration(source fs.FS, name string) (migration, error) {
	version, err := migrationVersion(name)
	if err != nil {
		return migration{}, fmt.Errorf("invalid migration %q: %w", name, err)
	}

	data, err := fs.ReadFile(source, "migrations/"+name)
	if err != nil {
		return migration{}, fmt.Errorf("read migration %q: %w", name, err)
	}

	replaces, err := baselineReplacesThrough(name, string(data), version)
	if err != nil {
		return migration{}, err
	}

	return migration{version: version, replacesThrough: replaces, name: name, sql: string(data)}, nil
}

// baselineMarker identifies the revision replaced by a consolidated migration.
const baselineMarker = "-- echo:replaces-through="

// baselineReplacesThrough validates the optional baseline header.
func baselineReplacesThrough(name, sql string, version int64) (int64, error) {
	if !strings.HasSuffix(name, "_baseline.sql") || version == 1 {
		return 0, nil
	}

	var replaces int64
	for line := range strings.SplitSeq(sql, "\n") {
		if after, ok := strings.CutPrefix(line, baselineMarker); ok {
			value, err := strconv.ParseInt(after, 10, 64)
			if err != nil || value != version-1 || replaces != 0 {
				return 0, fmt.Errorf("invalid baseline marker in %q", name)
			}
			replaces = value
		}

		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "--") {
			break
		}
	}

	if replaces == 0 {
		return 0, fmt.Errorf("missing baseline marker in %q", name)
	}

	return replaces, nil
}

// isMigrationFile selects regular SQL files from the migrations directory.
func isMigrationFile(entry fs.DirEntry) bool {
	return entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".sql")
}

// validMigrationDescription checks the descriptive component of a versioned SQL filename.
func validMigrationDescription(suffix string, hasSeparator bool) bool {
	return hasSeparator && suffix != ".sql" && strings.HasSuffix(suffix, ".sql")
}

// migrationVersion extracts a positive numeric prefix from a SQL migration filename.
func migrationVersion(name string) (int64, error) {
	prefix, suffix, ok := strings.Cut(name, "_")
	if !validMigrationDescription(suffix, ok) {
		return 0, errors.New("expected version_description.sql")
	}

	version, err := strconv.ParseInt(prefix, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse version: %w", err)
	}

	if version <= 0 {
		return 0, errors.New("migration version must be positive")
	}

	return version, nil
}

// Migrate applies pending schema changes atomically.
func (s *Store) Migrate(ctx context.Context, logger *slog.Logger) error {
	if logger == nil {
		return errors.New("database logger is required")
	}

	return s.migrate(ctx, logger, migrationFiles)
}

// migrate serializes schema changes across application instances.
func (s *Store) migrate(ctx context.Context, logger *slog.Logger, source fs.FS) error {
	migrations, err := loadMigrations(source)
	if err != nil {
		return err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}

	defer tx.Rollback(ctx) //nolint:errcheck

	if _, err := tx.Exec(ctx, `
SELECT pg_advisory_xact_lock($1::bigint)
`, migrationLockID); err != nil {
		return fmt.Errorf("lock migrations: %w", err)
	}

	if _, err := tx.Exec(ctx, `
CREATE TABLE IF NOT EXISTS echo_schema_migrations (
    version bigint PRIMARY KEY,
    name text NOT NULL,
    applied_at timestamptz NOT NULL DEFAULT now()
)
`); err != nil {
		return fmt.Errorf("create migration table: %w", err)
	}

	applied, err := s.applyMigrations(ctx, tx, migrations)
	if err != nil {
		return err
	}

	if err := s.verifyReceiverKey(ctx, tx); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit migrations: %w", err)
	}

	for _, name := range applied {
		logger.Info("applied database migration",
			"migration", name,
		)
	}

	return nil
}

// applyMigrations runs and records changes within the migration transaction.
func (s *Store) applyMigrations(ctx context.Context, tx pgx.Tx, migrations []migration) ([]string, error) {
	var applied []string
	var latest int64

	if err := tx.QueryRow(ctx, `SELECT coalesce(max(version), 0) FROM echo_schema_migrations`).Scan(&latest); err != nil {
		return nil, fmt.Errorf("read migration version: %w", err)
	}

	if latest > migrations[len(migrations)-1].version {
		return nil, fmt.Errorf("database version %d is newer than this binary", latest)
	}

	baseline := migrations[0]
	if latest > 0 && latest < baseline.version {
		if latest != baseline.replacesThrough {
			return nil, baselineUpgradeError(latest, baseline)
		}

		if _, err := tx.Exec(ctx, `INSERT INTO echo_schema_migrations (version, name) VALUES ($1, $2)`, baseline.version, baseline.name); err != nil {
			return nil, fmt.Errorf("adopt baseline: %w", err)
		}

		applied = append(applied, baseline.name)
	}

	for _, migration := range migrations {
		changed, err := applyMigration(ctx, tx, migration, latest)
		if err != nil {
			return nil, err
		}

		if !changed {
			continue
		}

		applied = append(applied, migration.name)
	}

	return applied, nil
}

// applyMigration checks, executes and records a single pending migration.
func applyMigration(ctx context.Context, tx pgx.Tx, migration migration, latest int64) (bool, error) {
	var appliedName string
	err := tx.QueryRow(ctx, `
SELECT name
FROM echo_schema_migrations
WHERE version = $1
`, migration.version).Scan(&appliedName)
	if err == nil {
		if appliedName != migration.name {
			return false, fmt.Errorf(
				"migration version %d: database records %q, expected %q; initialize a fresh database",
				migration.version,
				appliedName,
				migration.name,
			)
		}
		return false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("check migration %q: %w", migration.name, err)
	}

	if migration.version <= latest {
		return false, fmt.Errorf("missing recorded migration %q", migration.name)
	}

	if _, err := tx.Exec(ctx, migration.sql); err != nil {
		return false, fmt.Errorf("apply migration %q: %w", migration.name, err)
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO echo_schema_migrations (version, name)
VALUES ($1, $2)
`, migration.version, migration.name); err != nil {
		return false, fmt.Errorf("record migration %q: %w", migration.name, err)
	}

	return true, nil
}

// baselineUpgradeError identifies the release that can supply the missing migration.
func baselineUpgradeError(latest int64, baseline migration) error {
	const metricsRevision = 16
	message := fmt.Sprintf("database version %d must upgrade to version %d before adopting baseline %d", latest, baseline.replacesThrough, baseline.version)
	if baseline.replacesThrough == metricsRevision && latest == metricsRevision-1 {
		message += ". Run Echo v0.36.1 first, then restart with this version"
	}
	return errors.New(message)
}
