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
	var seq int64
	var streaks []int32
	err := tx.QueryRow(ctx, `
INSERT INTO signal_metric_state AS s (signal_id, name, sequence, streaks)
VALUES ($1, $2, 1, '{}')
ON CONFLICT (signal_id, name) DO UPDATE SET sequence = s.sequence + 1
RETURNING sequence, streaks
`, state.id, m.Name).Scan(&seq, &streaks)
	if err != nil {
		return err
	}

	if err := appendMetric(ctx, tx, state.id, m.Name, seq, now, v); err != nil {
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
func appendMetric(ctx context.Context, tx pgx.Tx, id, name string, seq int64, at time.Time, v float64) error {
	slot := (seq - 1) % signal.MetricHistoryLimit / metricChunkSize
	capacity := min(int64(metricChunkSize), signal.MetricHistoryLimit-slot*metricChunkSize)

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
