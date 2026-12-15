package postgres

import (
	"os"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/signal"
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
	require.NoError(t, s.db.QueryRow(ctx, "SELECT count(DISTINCT tableoid) FROM signal_events").Scan(&partitions))
	require.Equal(t, 4, partitions)
	require.NoError(t, s.DeleteSignal(ctx, m.ID))
	assertBatchHistory(t, s, ctx, m.ID, 0)
}
