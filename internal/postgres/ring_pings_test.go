package postgres

import (
	"context"
	"log/slog"
	"testing"
	"testing/fstest"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

// newRingSignal creates an isolated signal with the requested history limit.
func newRingSignal(t *testing.T, limit int) (*Store, context.Context, string) {
	t.Helper()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Ring"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	s.maintenancePolicy.PingHistoryLimit = limit
	require.NoError(t, s.InitializeMaintenance(ctx))
	return s, ctx, m.ID
}

// writeTiedPings writes a batch with one timestamp and a distinct event ID per ping.
func writeTiedPings(t *testing.T, s *Store, ctx context.Context, signalID string, at time.Time, count int) {
	t.Helper()

	var id pgtype.UUID
	require.NoError(t, id.Scan(signalID))

	writes := newPingWrites(1)
	require.NoError(t, writes.add(id, signal.Schedule{ExpectedEvery: time.Hour}, at, count))
	require.NoError(t, writeRing(ctx, s.db, batchPingSQL, count, writes.ids, writes.timestamps, writes.cronDue, writes.counts))
}

func TestRingWrites(t *testing.T) {
	t.Parallel()
	const limit = 4*pingChunkSize + 3
	s, ctx, signalID := newRingSignal(t, limit)

	now := time.Now().UTC().Truncate(time.Microsecond)
	writeTiedPings(t, s, ctx, signalID, now, limit+1)

	later := now.Add(time.Second)
	require.NoError(t, writeRing(ctx, s.db, singlePingSQL, 1, signalID, later, nil))

	var slots, entries, newest, previous int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(DISTINCT slot), count(*), count(*) FILTER (WHERE stamp = $1),
       count(*) FILTER (WHERE stamp = $2)
FROM signal_pings CROSS JOIN LATERAL unnest(timestamps) stamp
`, later, now).Scan(&slots, &entries, &newest, &previous))
	require.Equal(t, 5, slots)
	require.Equal(t, limit, entries)
	require.Equal(t, 1, newest)
	require.Equal(t, limit-1, previous)
}

func TestRingRollback(t *testing.T) {
	t.Parallel()
	s, ctx, id := newRingSignal(t, 1)
	first := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, writeRing(ctx, s.db, singlePingSQL, 1, id, first, nil))

	tx, err := s.db.Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, writeRing(ctx, tx, singlePingSQL, 1, id, first.Add(time.Minute), nil))
	require.NoError(t, tx.Rollback(ctx))

	var head int64
	var stamp time.Time
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT s.ping_sequence, p.timestamps[1]
FROM signal_state s JOIN signal_pings p ON p.signal_id=s.id
WHERE s.id=$1`, id).Scan(&head, &stamp))
	require.EqualValues(t, 1, head)
	require.True(t, stamp.Equal(first))
}

func TestRingPagination(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Ring pages"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	const limit = signal.HistoryPageSize + 3
	s.maintenancePolicy.PingHistoryLimit = limit
	require.NoError(t, s.InitializeMaintenance(ctx))

	// Force a timestamp tie across pages so only the cursor ID can break it.
	var id pgtype.UUID
	require.NoError(t, id.Scan(m.ID))
	writes := newPingWrites(1)
	require.NoError(t, writes.add(id, signal.Schedule{ExpectedEvery: time.Hour}, time.Now(), limit+5))
	require.NoError(t, writeRing(ctx, s.db, batchPingSQL, writes.events, writes.ids, writes.timestamps, writes.cronDue, writes.counts))

	query := signal.HistoryQuery{Kind: "ping", SignalID: m.ID}
	first, err := s.History(ctx, query)
	require.NoError(t, err)
	require.Len(t, first.Entries, signal.HistoryPageSize)
	require.NotEmpty(t, first.Next)
	query.Before, err = signal.ParseHistoryCursor(first.Next)
	require.NoError(t, err)
	second, err := s.History(ctx, query)
	require.NoError(t, err)
	require.Len(t, second.Entries, 3)
	require.Empty(t, second.Next)
	require.Less(t, second.Entries[0].ID, query.Before.ID)
}

func TestRingMigration(t *testing.T) {
	t.Parallel()
	source := fstest.MapFS{}
	files, err := migrationFiles.ReadDir("migrations")
	require.NoError(t, err)
	for _, file := range files {
		if file.Name() >= "014_" {
			continue
		}
		path := "migrations/" + file.Name()
		data, err := migrationFiles.ReadFile(path)
		require.NoError(t, err)
		source[path] = &fstest.MapFile{Data: data}
	}
	s := testStoreWithMigrations(t, source)
	ctx := t.Context()
	groupID := createGroup(t, s, "Upgrade")
	// Seed schema 013 without relying on columns introduced by later migrations.
	var id string
	require.NoError(t, s.db.QueryRow(ctx, `
INSERT INTO signals (group_id, title, slug, expected_every_ns)
VALUES ($1, 'Backup', 'backup', $2)
RETURNING id
`, groupID, int64(time.Hour)).Scan(&id))
	var ids []int64
	require.NoError(t, s.db.QueryRow(ctx, `
WITH old AS (
    INSERT INTO signal_events (signal_id, kind, occurred_at, execution_summary)
    SELECT $1, 'ping', now(), CASE WHEN n=18 THEN 'completed' ELSE '' END
    FROM generate_series(1,18) n RETURNING id
)
SELECT array_agg(id ORDER BY id) FROM old`, id).Scan(&ids))
	require.NoError(t, s.Migrate(ctx, slog.Default()))

	var migrated []int64
	var summary string
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT array_agg(id ORDER BY id), max(execution_summary)
FROM signal_activity WHERE signal_id=$1 AND kind='ping'`, id).Scan(&migrated, &summary))
	require.Equal(t, ids, migrated)
	require.Equal(t, "completed", summary)
	var chunks int
	require.NoError(t, s.db.QueryRow(ctx, "SELECT count(*) FROM signal_pings WHERE signal_id=$1", id).Scan(&chunks))
	require.Equal(t, 2, chunks)
}
