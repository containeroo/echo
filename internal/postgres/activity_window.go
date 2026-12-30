package postgres

import (
	"context"
	"errors"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
)

// ActivityCounts reads one signal and one interval without changing ping persistence.
func (s *Store) ActivityCounts(ctx context.Context, id string, window signal.ActivityWindow) (signal.ActivityCounts, error) {
	var counts signal.ActivityCounts
	if !window.ValidBucket() {
		return counts, signal.ErrInvalid
	}

	scope := group.FromContext(ctx)
	if !isBrowserGroupHistoryScope(ctx, scope) {
		return counts, group.ErrForbidden
	}

	_, where, args, err := signalReadScope(ctx, scope)
	if err != nil {
		return counts, err
	}

	// Count-based pruning removes the oldest pings first. A surviving earlier
	// ping proves this bucket is complete even if other signals were pruned.
	query := `
WITH visible AS (
    SELECT m.id
    FROM signals m
    JOIN groups g ON g.id = m.group_id
` + where + `
    AND m.id = $3::text::uuid
), retained AS (
    SELECT v.id,
           $4::timestamptz >= greatest(ms.history_floor, (SELECT since FROM activity_boundaries WHERE signal_id = v.id), now() - $7::bigint * interval '1 microsecond') AS complete,
           (st.ping_sequence = 0 OR EXISTS (
               SELECT 1 FROM signal_pings p WHERE p.signal_id = v.id AND p.timestamps[1] < $4
           ) OR st.ping_sequence = (
               SELECT coalesce(sum(cardinality(timestamps)), 0) FROM signal_pings WHERE signal_id = v.id
           )) AND (ms.pruned_ping_events = 0 OR EXISTS (
               SELECT 1 FROM signal_events e
               WHERE e.signal_id = v.id AND e.kind = 'ping' AND e.occurred_at < $4
           )) AS pings_complete
    FROM visible v JOIN signal_state st ON st.id = v.id CROSS JOIN maintenance_status ms
    WHERE ms.singleton
)
SELECT CASE WHEN r.complete AND r.pings_complete THEN count(*) FILTER (WHERE e.kind = 'ping') END,
       CASE WHEN r.complete THEN count(*) FILTER (WHERE e.kind = 'failure') END,
       CASE WHEN r.complete THEN count(*) FILTER (WHERE e.kind = 'missing' AND e.reason = $6) END
FROM retained r
LEFT JOIN signal_activity e ON e.signal_id = r.id
    AND e.occurred_at >= $4 AND e.occurred_at < $5
GROUP BY r.id, r.complete, r.pings_complete
`
	args = append(args, signalIDParameter(id), window.From, window.Until,
		scheduleBreachReason, s.maintenancePolicy.AvailabilityRetention.Microseconds())
	err = s.db.QueryRow(ctx, query, args...).Scan(&counts.Pings, &counts.Failures, &counts.Deadlines)
	if errors.Is(err, pgx.ErrNoRows) {
		return counts, signal.ErrUnknown
	}
	return counts, err
}
