package postgres

import (
	"context"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
	"github.com/jackc/pgx/v5"
)

// metricChunkSize limits how many samples PostgreSQL rewrites per observation.
const metricChunkSize = 16

// recordMetrics runs under the signal lock after duplicate detection. Unknown keys roll back the entire report.
func recordMetrics(ctx context.Context, tx pgx.Tx, state *reportState, values protocol.Metrics, now time.Time) error {
	if len(values) == 0 {
		return nil
	}

	var definitions []signal.Metric
	if err := tx.QueryRow(ctx, "SELECT metrics FROM signals WHERE id = $1", state.id).Scan(&definitions); err != nil {
		return err
	}

	remaining := len(values)
	for _, m := range definitions {
		v, ok := values[m.Name]
		if !ok {
			continue
		}

		if err := recordMetric(ctx, tx, state, m, v, now); err != nil {
			return err
		}

		remaining--
	}

	if remaining != 0 {
		return protocol.ErrInvalidMetrics
	}

	return nil
}

// recordMetric advances only the supplied metric and stores transitions with the observation.
func recordMetric(ctx context.Context, tx pgx.Tx, state *reportState, m signal.Metric, v float64, now time.Time) error {
	var seq, limit int64
	var streaks []int32
	err := tx.QueryRow(ctx, `
INSERT INTO signal_metric_state AS s (signal_id, name, sequence, streaks)
VALUES ($1, $2, 1, '{}')
ON CONFLICT (signal_id, name) DO UPDATE SET sequence = s.sequence + 1
RETURNING sequence, streaks, (SELECT metric_capacity FROM maintenance_status WHERE singleton)
`, state.id, m.Name).Scan(&seq, &streaks, &limit)
	if err != nil {
		return err
	}

	if err := appendMetric(ctx, tx, state.id, m.Name, seq, limit, now, v); err != nil {
		return err
	}

	if state.pauseMode != "" || len(m.Conditions) == 0 {
		return nil
	}

	return evaluateMetricConditions(ctx, tx, state.id, m, streaks, v, now)
}

// evaluateMetricConditions queues notifications only when a condition changes alert state.
func evaluateMetricConditions(ctx context.Context, tx pgx.Tx, id string, m signal.Metric, streaks []int32, v float64, now time.Time) error {
	if len(streaks) != len(m.Conditions) {
		streaks = make([]int32, len(m.Conditions))
	}

	for i, c := range m.Conditions {
		next, kind := c.Observe(int(streaks[i]), v)
		streaks[i] = int32(next)
		if kind == "" {
			continue
		}

		event := signal.Event{SignalID: id, Kind: kind, At: now, Reason: c.Reason(m.Name, v)}
		if err := recordEvent(ctx, tx, event); err != nil {
			return err
		}
	}

	_, err := tx.Exec(ctx, `
UPDATE signal_metric_state SET streaks = $3
WHERE signal_id = $1 AND name = $2 AND streaks IS DISTINCT FROM $3
`, id, m.Name, streaks)
	return err
}

// appendMetric drops one previous-cycle sample per append, including in the shorter final slot.
func appendMetric(ctx context.Context, tx pgx.Tx, id, name string, seq, limit int64, at time.Time, v float64) error {
	slot := (seq - 1) % limit / metricChunkSize
	capacity := min(int64(metricChunkSize), limit-slot*metricChunkSize)

	_, err := tx.Exec(ctx, `
INSERT INTO signal_metric_history AS h (signal_id, name, slot, sequence, timestamps, samples)
VALUES ($1, $2, $3, $4, ARRAY[$5::timestamptz], ARRAY[$6::float8])
ON CONFLICT (signal_id, name, slot) DO UPDATE SET
    sequence = excluded.sequence,
    timestamps = (h.timestamps || excluded.timestamps)[greatest(1, cardinality(h.timestamps) + 2 - $7):],
    samples = (h.samples || excluded.samples)[greatest(1, cardinality(h.samples) + 2 - $7):]
`, id, name, slot, seq, at, v, capacity)
	return err
}

// configureMetrics repacks existing samples under the same startup lock as the ping ring.
func configureMetrics(ctx context.Context, tx pgx.Tx, limit int) error {
	if limit == 0 {
		return nil
	}
	var previous int
	if err := tx.QueryRow(ctx, "SELECT metric_capacity FROM maintenance_status WHERE singleton").Scan(&previous); err != nil {
		return err
	}
	if previous == limit {
		return nil
	}
	if _, err := tx.Exec(ctx, "LOCK TABLE signal_metric_state, signal_metric_history IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
WITH removed AS (
    DELETE FROM signal_metric_history RETURNING *
), ranked AS (
    SELECT h.signal_id, h.name, s.sequence, item.at, item.value,
           row_number() OVER (PARTITION BY h.signal_id, h.name ORDER BY item.at DESC, h.sequence DESC, item.idx DESC) AS age
    FROM removed h JOIN signal_metric_state s USING (signal_id, name)
    CROSS JOIN LATERAL unnest(h.timestamps, h.samples) WITH ORDINALITY item(at, value, idx)
), retained AS (
    SELECT *, sequence - age + 1 AS n FROM ranked WHERE age <= $1::bigint
)
INSERT INTO signal_metric_history(signal_id, name, slot, sequence, timestamps, samples)
SELECT signal_id, name, mod(n - 1, $1) / $2::bigint, max(n),
       array_agg(at ORDER BY n), array_agg(value ORDER BY n)
FROM retained GROUP BY 1, 2, 3
`, limit, metricChunkSize)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE maintenance_status SET metric_capacity = $1 WHERE singleton", limit)
	return err
}
