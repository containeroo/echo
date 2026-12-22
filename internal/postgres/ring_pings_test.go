package postgres

import (
	"log/slog"
	"testing"
	"testing/fstest"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestRingWrites(t *testing.T) {
	t.Parallel()
	const limit = 67
	const width = pingChunkSize

	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Ring"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	s.maintenancePolicy.PingHistoryLimit = limit
	require.NoError(t, s.InitializeMaintenance(ctx))

	var id pgtype.UUID
	require.NoError(t, id.Scan(m.ID))
	now := time.Now().UTC().Truncate(time.Microsecond)
	writes := newPingWrites(1)
	require.NoError(t, writes.add(id, signal.Schedule{ExpectedEvery: time.Hour}, now, limit+1))
	require.NoError(t, writeRing(ctx, s.db, batchPingSQL, limit+1, writes.ids, writes.timestamps, writes.cronDue, writes.counts))
	later := now.Add(time.Second)
	require.NoError(t, writeRing(ctx, s.db, singlePingSQL, 1, m.ID, later, nil))

	var slots, entries, newest, previous int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(DISTINCT slot), count(*), count(*) FILTER (WHERE stamp = $1),
       count(*) FILTER (WHERE stamp = $2)
FROM signal_pings CROSS JOIN LATERAL unnest(timestamps) stamp
`, later, now).Scan(&slots, &entries, &newest, &previous))
	require.Equal(t, (limit+width-1)/width, slots)
	require.Equal(t, limit, entries)
	require.Equal(t, 1, newest)
	require.Equal(t, limit-1, previous)

	tx, err := s.db.Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, writeRing(ctx, tx, singlePingSQL, 1, m.ID, later, nil))
	require.NoError(t, tx.Rollback(ctx))
	var head int64
	require.NoError(t, s.db.QueryRow(ctx, "SELECT ping_sequence FROM signal_state WHERE id=$1", m.ID).Scan(&head))
	require.EqualValues(t, limit+2, head)

	s.maintenancePolicy.PingHistoryRevision++
	s.maintenancePolicy.PingHistoryLimit = 7
	require.NoError(t, s.InitializeMaintenance(ctx))
	s.maintenancePolicy.PingHistoryRevision++
	s.maintenancePolicy.PingHistoryLimit = 0
	require.NoError(t, s.InitializeMaintenance(ctx))
	require.NoError(t, s.db.QueryRow(ctx, "SELECT count(DISTINCT id) FROM signal_activity WHERE kind='ping'").Scan(&entries))
	require.Equal(t, 7, entries)

	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()
	_, err = s.expireRingStep(ctx, conn.Conn(), later)()
	require.NoError(t, err)
	require.NoError(t, s.db.QueryRow(ctx, "SELECT count(*) FROM signal_activity WHERE kind='ping'").Scan(&entries))
	require.Equal(t, 1, entries)
}

func TestRingPagination(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Ring pages"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	const limit = signal.HistoryPageSize + 3
	s.maintenancePolicy.PingHistoryLimit = limit
	require.NoError(t, s.InitializeMaintenance(ctx))

	// All entries share a timestamp, including those across the wrap boundary.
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
	ctx := scoped(t, "admin", createGroup(t, s, "Upgrade"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	var ids []int64
	require.NoError(t, s.db.QueryRow(ctx, `
WITH old AS (
    INSERT INTO signal_events (signal_id, kind, occurred_at, execution_summary)
    SELECT $1, 'ping', now(), CASE WHEN n=18 THEN 'completed' ELSE '' END
    FROM generate_series(1,18) n RETURNING id
)
SELECT array_agg(id ORDER BY id) FROM old`, m.ID).Scan(&ids))
	require.NoError(t, s.Migrate(ctx, slog.Default()))

	var migrated []int64
	var summary string
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT array_agg(id ORDER BY id), max(execution_summary)
FROM signal_activity WHERE signal_id=$1 AND kind='ping'`, m.ID).Scan(&migrated, &summary))
	require.Equal(t, ids, migrated)
	require.Equal(t, "completed", summary)
	var chunks int
	require.NoError(t, s.db.QueryRow(ctx, "SELECT count(*) FROM signal_pings WHERE signal_id=$1", m.ID).Scan(&chunks))
	require.Equal(t, 2, chunks)
}

func TestRingInactiveSignal(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Expiry"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Inactive", ExpectedEvery: time.Hour})
	s.maintenancePolicy.PingHistoryLimit = 0
	require.NoError(t, s.InitializeMaintenance(ctx))
	now := time.Now().UTC().Truncate(time.Microsecond)
	old := now.Add(-s.maintenancePolicy.HistoryRetention - time.Hour)
	require.NoError(t, writeRing(ctx, s.db, singlePingSQL, 1, m.ID, old, nil))
	require.NoError(t, s.RequestMaintenance(ctx))
	require.NoError(t, s.RunMaintenance(ctx))

	var chunks int
	require.NoError(t, s.db.QueryRow(ctx, "SELECT count(*) FROM signal_pings WHERE signal_id=$1", m.ID).Scan(&chunks))
	require.Zero(t, chunks)

	// The first success restores the overdue signal. Only the next is ordinary.
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	require.Equal(t, []string{"missing", "restored"}, failureEventKinds(t, s, ctx, m.ID))
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	page, err := s.History(ctx, signal.HistoryQuery{Kind: "ping", SignalID: m.ID})
	require.NoError(t, err)
	require.Len(t, page.Entries, 1)
}
