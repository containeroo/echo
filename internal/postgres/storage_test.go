package postgres

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStorage(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := t.Context()
	initial, err := s.Storage(ctx, false)
	require.NoError(t, err)
	require.NotEmpty(t, initial.Size)
	require.Len(t, initial.Tables, 10)
	require.Empty(t, initial.DailyChange)
	require.False(t, initial.Scanned)

	_, err = s.db.Exec(ctx, `
INSERT INTO storage_samples VALUES (now() - interval '25 hours', 1024), (now() - interval '8 days', 2048)
`)
	require.NoError(t, err)
	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	sampleStorage(ctx, conn.Conn())
	sampleStorage(ctx, conn.Conn())
	conn.Release()

	var count int
	require.NoError(t, s.db.QueryRow(ctx, "SELECT count(*) FROM storage_samples").Scan(&count))
	require.Equal(t, 2, count)
	snapshot, err := s.Storage(ctx, true)
	require.NoError(t, err)
	require.NotEmpty(t, snapshot.DailyChange)
	require.True(t, snapshot.Scanned)
	require.False(t, snapshot.ScanFailed)
	require.Nil(t, snapshot.Oldest)
}
