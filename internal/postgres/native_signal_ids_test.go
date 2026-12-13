package postgres

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNativeSignalIDMigration(t *testing.T) {
	t.Parallel()
	s := testStoreWithMigrations(t, migrationsThrough(t, 22))
	groupID := createGroup(t, s, "Native identifiers")
	ctx := scoped(t, "admin", groupID)
	const id = "abcdef01-2345-6789-abcd-ef0123456789"
	r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: "webhook"})
	_, err := s.db.Exec(ctx, `
INSERT INTO signals (id, group_id, title, slug, ping_alias, expected_every_ns)
VALUES ($1, $2, 'Backup', 'backup', 'backup', 3600000000000)
`, id, groupID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_state SET last_ping = now() WHERE id = $1`, id)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `INSERT INTO signal_receivers (signal_id, receiver_id, enabled) VALUES ($1, $2, false)`, id, r.ID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `INSERT INTO signal_events (signal_id, kind, occurred_at) VALUES ($1, 'ping', now())`, id)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
INSERT INTO signal_runs (signal_id, run_id, started_at, finished_at, outcome)
VALUES ($1, 'abcdef01-2345-6789-abcd-ef0123456790', now() - interval '1 second', now(), 'success')
`, id)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `INSERT INTO signal_pauses (signal_id, started_at, ended_at) VALUES ($1, now() - interval '2 hours', now() - interval '1 hour')`, id)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE maintenance_status SET ping_cursor = $1, pruned_ping_events = 17`, id)
	require.NoError(t, err)

	// Compare complete rows: UUID JSON representations must match the former strings.
	before := signalIDMigrationSnapshot(t, s, ctx)
	require.NoError(t, s.Migrate(ctx, slog.Default()))
	require.NoError(t, s.Migrate(ctx, slog.Default()))
	assert.Equal(t, before, signalIDMigrationSnapshot(t, s, ctx))
	var typed int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*)
FROM information_schema.columns
WHERE table_schema = current_schema()
  AND data_type = 'uuid'
  AND ((table_name IN ('signals', 'signal_state') AND column_name = 'id')
    OR (table_name IN ('signal_events', 'signal_receivers', 'signal_runs', 'signal_pauses') AND column_name = 'signal_id'))
`).Scan(&typed))
	assert.Equal(t, 6, typed)
	var cursor string
	var pruned int64
	require.NoError(t, s.db.QueryRow(ctx, `SELECT ping_cursor, pruned_ping_events FROM maintenance_status WHERE singleton`).Scan(&cursor, &pruned))
	assert.Empty(t, cursor)
	assert.EqualValues(t, 17, pruned)

	// Existing public identifiers, aliases and assignments continue to resolve after migration.
	record, err := s.Signal(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, id, record.ID)
	assert.Equal(t, "backup", record.PingAlias)
	assert.Equal(t, []string{r.ID}, record.DisabledReceivers)
	require.NoError(t, s.Ping(ctx, "backup", ""))
	require.NoError(t, s.Ping(ctx, id, ""))
	_, err = s.ExecutionHistory(ctx, id, "24h")
	require.NoError(t, err)
	_, err = s.Availability(ctx, id)
	require.NoError(t, err)

	// Both sides of the one-to-one state relationship retain their original constraints.
	_, err = s.db.Exec(ctx, `DELETE FROM signal_state WHERE id = $1`, id)
	require.Error(t, err)
	require.NoError(t, s.DeleteSignal(ctx, id))
	var remaining int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT (SELECT count(*) FROM signal_state) + (SELECT count(*) FROM signal_events)
     + (SELECT count(*) FROM signal_receivers) + (SELECT count(*) FROM signal_runs)
     + (SELECT count(*) FROM signal_pauses)
`).Scan(&remaining))
	assert.Zero(t, remaining)
}

// signalIDMigrationSnapshot captures complete configuration, runtime and related records without type-dependent decoding.
func signalIDMigrationSnapshot(t *testing.T, s *Store, ctx context.Context) string {
	t.Helper()
	var snapshot string
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT jsonb_build_array(
    (SELECT jsonb_agg(to_jsonb(s) ORDER BY id) FROM signals s),
    (SELECT jsonb_agg(to_jsonb(st) ORDER BY id) FROM signal_state st),
    (SELECT jsonb_agg(to_jsonb(e) ORDER BY id) FROM signal_events e),
    (SELECT jsonb_agg(to_jsonb(r) ORDER BY signal_id, receiver_id) FROM signal_receivers r),
    (SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM signal_runs r),
    (SELECT jsonb_agg(to_jsonb(p) ORDER BY id) FROM signal_pauses p)
)::text
`).Scan(&snapshot))
	return snapshot
}

func TestNativeSignalIDMigrationRejectsNoncanonicalIDs(t *testing.T) {
	t.Parallel()
	s := testStoreWithMigrations(t, migrationsThrough(t, 22))
	ctx := t.Context()
	groupID := createGroup(t, s, "Noncanonical identifiers")
	_, err := s.db.Exec(ctx, `
INSERT INTO signals (id, group_id, title, slug, expected_every_ns)
VALUES ('noncanonical', $1, 'Backup', 'backup', 3600000000000)
`, groupID)
	require.NoError(t, err)
	require.ErrorContains(t, s.Migrate(ctx, slog.Default()), "canonical lowercase UUID identifiers")
	var kind, id string
	require.NoError(t, s.db.QueryRow(ctx, `SELECT pg_typeof(id)::text, id FROM signals`).Scan(&kind, &id))
	assert.Equal(t, "text", kind)
	assert.Equal(t, "noncanonical", id)
}

func TestNativeSignalAddressResolution(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Address resolution"))
	a := createSignal(t, s, ctx, signal.Record{Title: "A", ExpectedEvery: time.Hour, PingAlias: "backup-a"})
	b := createSignal(t, s, ctx, signal.Record{Title: "B", ExpectedEvery: time.Hour})
	c := createSignal(t, s, ctx, signal.Record{Title: "C", ExpectedEvery: time.Hour})
	assert.ErrorIs(t, s.Ping(ctx, "not-a-uuid", ""), signal.ErrUnknown)
	assert.ErrorIs(t, s.Ping(ctx, strings.ReplaceAll(a.ID, "-", ""), ""), signal.ErrUnknown)
	result := s.processPingBatch(ctx, []ingestion.Ping{
		{Address: a.PingAlias},
		{Address: b.ID},
		{Address: "not-a-uuid"},
		{Address: strings.ReplaceAll(c.ID, "-", "")},
	})
	require.Len(t, result.Errors, 4)
	require.NoError(t, result.Errors[0])
	require.NoError(t, result.Errors[1])
	assert.ErrorIs(t, result.Errors[2], signal.ErrUnknown)
	assert.ErrorIs(t, result.Errors[3], signal.ErrUnknown)
	assert.Equal(t, 2, result.Committed)
	assert.Zero(t, result.Fallback)
	_, err := s.Signal(ctx, "not-a-uuid")
	assert.ErrorIs(t, err, signal.ErrUnknown)
	_, err = s.Availability(ctx, "not-a-uuid")
	assert.ErrorIs(t, err, signal.ErrUnknown)
	_, err = s.ExecutionHistory(ctx, "not-a-uuid", "24h")
	assert.ErrorIs(t, err, signal.ErrUnknown)
	assert.ErrorIs(t, s.DeleteSignal(ctx, "not-a-uuid"), signal.ErrUnknown)
	assertBatchHistory(t, s, ctx, a.ID, 1)
	assertBatchHistory(t, s, ctx, b.ID, 1)
	assertBatchHistory(t, s, ctx, c.ID, 0)
}
