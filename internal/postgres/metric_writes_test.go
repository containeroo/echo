package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMetricReports(t *testing.T) {
	t.Parallel()

	t.Run("correlated retries and omitted values cannot advance the alert streak", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Metrics"))
		receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: signal.ReceiverWebhook})
		zero := 0.0
		condition := signal.MetricCondition{Operator: "eq", Value: &zero, Consecutive: 2}

		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Import",
			ExpectedEvery: time.Hour,
			Receivers:     []string{receiver.ID},
			Metrics: []signal.Metric{
				{Name: "errors", Conditions: []signal.MetricCondition{condition}},
				{Name: "rows"},
			},
		})
		require.Len(t, m.Metrics, 2)

		send := func(id string, values protocol.Metrics) {
			t.Helper()
			require.NoError(t, s.ReportExecution(ctx, m.ID, "", protocol.RunReport{ID: id, Action: protocol.RunSuccess, Metrics: values}))
		}

		id := protocol.NewRunID()
		send(id, protocol.Metrics{"errors": 1})
		send(id, protocol.Metrics{"errors": 1})
		send("", protocol.Metrics{"rows": 3})

		history, err := s.MetricHistory(ctx, m.ID)
		require.NoError(t, err)

		require.Len(t, history, 2)
		errorsMetric, rowsMetric := history[0], history[1]
		assert.Len(t, errorsMetric.Samples, 1)
		assert.Equal(t, []int{1}, errorsMetric.Streaks)
		assert.Len(t, rowsMetric.Samples, 1)

		send("", protocol.Metrics{"errors": 1})
		send("", protocol.Metrics{"errors": 1})
		send("", protocol.Metrics{"errors": 0})

		var events []string
		require.NoError(t, s.db.QueryRow(ctx, `
SELECT array_agg(e.kind ORDER BY e.id)
FROM signal_events e JOIN deliveries d ON e.id = d.event_id
WHERE e.signal_id = $1 AND d.receiver_id = $2
`, m.ID, receiver.ID).Scan(&events))
		assert.Equal(t, []string{"metric_failed", "metric_recovered"}, events)

		current, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)

		assert.Equal(t, signal.Active, current.Status)
	})

	t.Run("unknown metric rolls back the ping and valid samples", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Rollback"))

		m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Copy", ExpectedEvery: time.Hour, Metrics: []signal.Metric{{Name: "bytes"}}})
		err := s.ReportExecution(ctx, m.ID, "", protocol.RunReport{Action: protocol.RunSuccess, Metrics: protocol.Metrics{"bytes": 10, "typo": 1}})
		require.ErrorIs(t, err, protocol.ErrInvalidMetrics)
		assertRolledBackPing(t, s, ctx, m.ID)

		history, err := s.MetricHistory(ctx, m.ID)
		require.NoError(t, err)

		require.Len(t, history, 1)
		assert.Empty(t, history[0].Samples)
	})
}

func TestMetricConfigurationChanges(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Configuration"))
	zero := 0.0
	condition := signal.MetricCondition{Operator: "eq", Value: &zero, Consecutive: 2}

	m := createSignal(t, s, ctx, signal.SaveRequest{
		Title: "Export", ExpectedEvery: time.Hour,
		Metrics: []signal.Metric{{Name: "errors", Conditions: []signal.MetricCondition{condition}}},
	})
	require.NoError(t, s.ReportExecution(ctx, m.ID, "", protocol.RunReport{
		Action: protocol.RunFailure, Metrics: protocol.Metrics{"errors": 3},
	}))

	m.Metrics[0].Conditions[0].Consecutive = 3

	_, err := s.SaveSignal(ctx, replacementRequest(m))
	require.NoError(t, err)

	history, err := s.MetricHistory(ctx, m.ID)
	require.NoError(t, err)

	require.Len(t, history, 1)
	assert.Empty(t, history[0].Streaks)
	require.Len(t, history[0].Samples, 1)
	assert.Equal(t, 3.0, history[0].Samples[0].Value)

	m.Metrics = nil

	_, err = s.SaveSignal(ctx, replacementRequest(m))
	require.NoError(t, err)

	var count int
	require.NoError(t, s.db.QueryRow(ctx, "SELECT count(*) FROM signal_metric_history WHERE signal_id = $1", m.ID).Scan(&count))
	assert.Zero(t, count)
}
