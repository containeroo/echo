package postgres

import "context"

// Counts returns a consistent snapshot of the monitoring and notification backlog.
func (s *Store) Counts(ctx context.Context) (signals, alerting, pending int64, err error) {
	err = s.db.QueryRow(ctx, `
SELECT
    count(*),
    count(*) FILTER (WHERE alerting),
    (
        SELECT count(*)
        FROM deliveries
    )
FROM signals
`).Scan(&signals, &alerting, &pending)
	return signals, alerting, pending, err
}
