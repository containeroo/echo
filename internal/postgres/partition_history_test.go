package postgres

import (
	"os"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/internal/status"
	"github.com/stretchr/testify/require"
)

func TestPartitionHistory(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "History"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Partition", ExpectedEvery: time.Hour})
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	script, err := os.ReadFile("../../deploy/postgres/partition-history.sql")
	require.NoError(t, err)
	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	_, err = conn.Exec(ctx, string(script))
	conn.Release()
	require.NoError(t, err)

	requests := make([]ingestion.Ping, 64)
	for i := range requests {
		requests[i].Address = m.ID
	}
	result := s.processPingBatch(ctx, requests)
	require.Equal(t, len(requests), result.Committed)
	assertBatchHistory(t, s, ctx, m.ID, 65)
	var partitions int
	require.NoError(t, s.db.QueryRow(ctx, "SELECT count(*) FROM pg_inherits WHERE inhparent = 'signal_events'::regclass").Scan(&partitions))
	require.Equal(t, 4, partitions)
	// The status view must still read the replacement history table.
	settings := status.Settings{Visibility: status.Public, Label: "Partition"}
	require.NoError(t, s.SetPublication(ctx, m.ID, settings, false))

	saved, err := s.Publication(ctx, m.ID)
	require.NoError(t, err)

	item, err := s.StatusReader().Lookup(ctx, saved.Key, true)
	require.NoError(t, err)
	require.NotNil(t, item.Availability)
	require.Equal(t, 100.0, *item.Availability)

	require.NoError(t, s.DeleteSignal(ctx, m.ID))
	assertBatchHistory(t, s, ctx, m.ID, 0)
}
