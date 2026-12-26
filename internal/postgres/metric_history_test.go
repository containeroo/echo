package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMetricHistoryRetention(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Retention"))

	m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Export", ExpectedEvery: time.Hour, Metrics: []signal.Metric{{Name: "bytes"}}})

	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)

	defer conn.Release()

	_, err = conn.Exec(ctx, `
INSERT INTO signal_metric_state (signal_id, name, sequence, streaks)
VALUES ($1, 'bytes', $2, '{}')
`, m.ID, signal.MetricHistoryLimit+1)
	require.NoError(t, err)

	now := time.Now().UTC().Truncate(time.Microsecond)

	tx, err := conn.Begin(ctx)
	require.NoError(t, err)

	defer tx.Rollback(ctx) // nolint:errcheck

	for i := range signal.MetricHistoryLimit + 1 {
		at := now.Add(time.Duration(i-signal.MetricHistoryLimit) * time.Second)
		require.NoError(t, appendMetric(ctx, tx, m.ID, "bytes", int64(i+1), at, float64(i)))
	}

	require.NoError(t, tx.Commit(ctx))

	history, err := s.MetricHistory(ctx, m.ID)
	require.NoError(t, err)

	require.Len(t, history, 1)
	samples := history[0].Samples
	require.Len(t, samples, signal.MetricHistoryLimit)
	assert.Equal(t, 1.0, samples[0].Value)
	assert.Equal(t, float64(signal.MetricHistoryLimit), samples[len(samples)-1].Value)

	more, err := expireMetricStep(ctx, conn.Conn(), now.Add(-time.Second))()
	require.NoError(t, err)

	assert.False(t, more)

	history, err = s.MetricHistory(ctx, m.ID)
	require.NoError(t, err)

	require.Len(t, history, 1)
	require.Len(t, history[0].Samples, 2)
	assert.Equal(t, float64(signal.MetricHistoryLimit-1), history[0].Samples[0].Value)
}
