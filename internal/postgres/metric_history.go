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
	cutoff := time.Now().Add(-s.maintenancePolicy.HistoryRetention)
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := requireExecutionHistorySignal(ctx, tx, scope, id); err != nil {
			return err
		}

		var err error
		result, err = readMetricSeries(ctx, tx, id, cutoff)
		return err
	})
	return result, err
}

// readMetricSeries fetches each definition once, including metrics without observations.
func readMetricSeries(ctx context.Context, tx pgx.Tx, id string, cutoff time.Time) ([]signal.MetricSeries, error) {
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
    WHERE h.signal_id = s.signal_id AND h.name = s.name AND t.observed >= $2
) history ON true
WHERE m.id = $1
ORDER BY d.pos
`, id, cutoff)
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

// expireMetricStep trims mixed-age chunks and removes empty ones under the normal maintenance budget.
func expireMetricStep(ctx context.Context, conn *pgx.Conn, cutoff time.Time) retentionStep {
	return func() (bool, error) {
		var count int
		err := conn.QueryRow(ctx, `
WITH expired AS MATERIALIZED (
    SELECT h.ctid AS tid, h.timestamps, h.samples
    FROM signal_metric_history h
    WHERE $1::timestamptz > ANY(h.timestamps)
    LIMIT $2 FOR UPDATE SKIP LOCKED
), kept AS (
    SELECT tid, array_agg(at ORDER BY idx) AS stamps, array_agg(value ORDER BY idx) AS vals
    FROM expired CROSS JOIN LATERAL unnest(timestamps, samples) WITH ORDINALITY t(at, value, idx)
    WHERE at >= $1 GROUP BY tid
), trimmed AS (
    UPDATE signal_metric_history h SET timestamps = k.stamps, samples = k.vals
    FROM kept k WHERE h.ctid = k.tid
), removed AS (
    DELETE FROM signal_metric_history h USING expired e
    WHERE h.ctid = e.tid AND NOT EXISTS (SELECT FROM kept WHERE tid = e.tid)
)
SELECT count(*) FROM expired
`, cutoff, retentionBatchSize).Scan(&count)
		return count == retentionBatchSize, err
	}
}
