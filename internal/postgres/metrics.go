package postgres

import (
	"context"

	"github.com/containeroo/echo/internal/signal"
)

// OperationalSnapshot reads all database-backed metrics in one consistent statement.
func (s *Store) OperationalSnapshot(ctx context.Context) (signal.OperationalSnapshot, error) {
	var snapshot signal.OperationalSnapshot
	err := s.db.QueryRow(ctx, `
WITH monitoring AS (
    SELECT count(*) AS signals, count(*) FILTER (WHERE alerting) AS alerting
    FROM signal_state
), queue AS (
    SELECT
        count(*) AS pending,
        count(*) FILTER (WHERE d.lease_expires_at > statement_timestamp()) AS inflight,
        count(*) FILTER (WHERE d.lease_expires_at <= statement_timestamp()) AS expired,
        greatest(0, extract(epoch FROM statement_timestamp() - min(h.queued_at)))::float8 AS age
    FROM deliveries d
    LEFT JOIN notification_deliveries h ON h.event_id = d.event_id AND h.receiver_id = d.receiver_id
), outcomes AS (
    SELECT
        count(*) FILTER (WHERE status = 'delivered') AS delivered,
        count(*) FILTER (WHERE status = 'exhausted') AS exhausted,
        count(*) FILTER (WHERE status = 'cancelled') AS cancelled
    FROM notification_deliveries
    WHERE finished_at IS NOT NULL
)
SELECT
    monitoring.signals,
    monitoring.alerting,
    queue.pending,
    queue.inflight,
    queue.expired,
    queue.age,
    greatest(0, extract(epoch FROM statement_timestamp() - (`+nextOverdueSignalDeadlineSQL+`)))::float8,
    outcomes.delivered,
    outcomes.exhausted,
    outcomes.cancelled
FROM monitoring CROSS JOIN queue CROSS JOIN outcomes
`).Scan(
		&snapshot.Signals,
		&snapshot.Alerting,
		&snapshot.Pending,
		&snapshot.Inflight,
		&snapshot.ExpiredLeases,
		&snapshot.QueueAgeSeconds,
		&snapshot.SchedulerLagSeconds,
		&snapshot.Delivered,
		&snapshot.Exhausted,
		&snapshot.Cancelled,
	)
	if err != nil {
		return signal.OperationalSnapshot{}, err
	}
	return snapshot, nil
}
