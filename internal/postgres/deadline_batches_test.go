package postgres

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeadlineBatches(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	groupID := createGroup(t, s, "Outage")
	ctx := scoped(t, "admin", groupID)
	const total = 2*deadlineBatchSize + 3
	_, err := s.db.Exec(ctx, `
INSERT INTO signals (group_id, title, slug, expected_every_ns, last_ping)
SELECT $1, 'Outage ' || n, 'outage-' || n, 3600000000000, now() - interval '2 hours'
FROM generate_series(1, $2::integer) n
`, groupID, total)
	require.NoError(t, err)

	var committed int
	for _, want := range []int{deadlineBatchSize, deadlineBatchSize, 3, 0} {
		processed, err := s.MarkMissing(ctx)
		require.NoError(t, err)
		require.Equal(t, want, processed)
		committed += want
		var missing int
		require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signals WHERE group_id = $1 AND alerting`, groupID).Scan(&missing))
		assert.Equal(t, committed, missing)
		if want == deadlineBatchSize {
			next, err := s.NextSignalDeadline(ctx)
			require.NoError(t, err)
			assert.False(t, next.IsZero())
			assert.True(t, next.Before(time.Now()))
		}
	}

	var missing, events, distinctSignals int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signals WHERE group_id = $1 AND alerting`, groupID).Scan(&missing))
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*), count(DISTINCT e.signal_id)
FROM signal_events e JOIN signals s ON s.id = e.signal_id
WHERE s.group_id = $1 AND e.kind = 'missing'
`, groupID).Scan(&events, &distinctSignals))
	assert.Equal(t, total, missing)
	assert.Equal(t, total, events)
	assert.Equal(t, total, distinctSignals)
	next, err := s.NextSignalDeadline(ctx)
	require.NoError(t, err)
	assert.True(t, next.IsZero())
}
