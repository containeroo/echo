package postgres

import (
	"context"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
)

// MetricHistory reads definitions, alert state and observations from the same authorized snapshot.
func (s *Store) MetricHistory(ctx context.Context, id string) ([]signal.MetricSeries, error) {
	scope := group.FromContext(ctx)
	if !isBrowserGroupHistoryScope(ctx, scope) {
		return nil, group.ErrForbidden
	}

	var result []signal.MetricSeries
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := requireExecutionHistorySignal(ctx, tx, scope, id); err != nil {
			return err
		}

		var err error
		result, err = readMetricSeries(ctx, tx, id)
		return err
	})
	return result, err
}

// readMetricSeries fetches each definition once, including metrics without observations.
func readMetricSeries(ctx context.Context, tx pgx.Tx, id string) ([]signal.MetricSeries, error) {
	rows, err := tx.Query(ctx, `
SELECT d.definition, coalesce(s.streaks, '{}'), history.stamps, history.vals
FROM signals m
CROSS JOIN LATERAL jsonb_array_elements(m.metrics) WITH ORDINALITY d(definition, pos)
LEFT JOIN signal_metric_state s ON s.signal_id = m.id AND s.name = d.definition->>'name'
LEFT JOIN LATERAL (
    SELECT array_agg(t.observed ORDER BY t.observed, h.sequence, t.idx) AS stamps,
           array_agg(t.value ORDER BY t.observed, h.sequence, t.idx) AS vals
    FROM signal_metric_history h
    CROSS JOIN LATERAL unnest(h.timestamps, h.samples) WITH ORDINALITY t(observed, value, idx)
    WHERE h.signal_id = s.signal_id AND h.name = s.name
) history ON true
WHERE m.id = $1
ORDER BY d.pos
`, id)
	if err != nil {
		return nil, err
	}

	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (signal.MetricSeries, error) {
		var series signal.MetricSeries
		var times []time.Time
		var values []float64
		if err := row.Scan(&series.Metric, &series.Streaks, &times, &values); err != nil {
			return series, err
		}

		series.Samples = make([]signal.MetricSample, len(times))
		for i, at := range times {
			series.Samples[i] = signal.MetricSample{At: at, Value: values[i]}
		}

		return series, nil
	})
}
