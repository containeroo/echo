package postgres

import (
	"context"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/jackc/pgx/v5"
)

// countPageSQL scopes each limit query to the requests locked by this batch.
const countPageSQL = `
WITH page AS MATERIALIZED (
    SELECT unnest($1::text[])::uuid AS id
), candidates AS (
    SELECT excess.id FROM page p
    CROSS JOIN LATERAL (
`

// countProgressSQL leaves full batches queued for another pass.
const countProgressSQL = `
SELECT count(*) FROM removed
`

// archiveEventsSQL keeps exact incident times without retaining event payloads.
const archiveEventsSQL = `
, archived AS (
    INSERT INTO availability_archive(signal_id, kind, started_at, ended_at)
    SELECT signal_id, kind, outage_start, occurred_at FROM removed
    WHERE (kind = 'missing' OR (kind IN ('restored', 'paused') AND outage_start IS NOT NULL))
      AND occurred_at >= (SELECT now() - availability_window FROM maintenance_status WHERE singleton)
), boundaries AS (
    INSERT INTO activity_boundaries(signal_id, since)
    SELECT signal_id, max(occurred_at) FROM removed GROUP BY signal_id
    ON CONFLICT (signal_id) DO UPDATE SET since = greatest(activity_boundaries.since, excluded.since)
)
`

// limitEventsSQL counts protected events among the newest rows but never removes them.
const limitEventsSQL = countPageSQL + `
        SELECT id FROM signal_events
        WHERE signal_id = p.id AND kind <> 'ping'
        ORDER BY occurred_at DESC, id DESC OFFSET $2
    ) excess
    JOIN signal_events e ON e.id = excess.id
    WHERE NOT EXISTS (SELECT 1 FROM notification_deliveries n WHERE n.event_id = e.id)
      AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.event_id = e.id)
    LIMIT $3 FOR UPDATE OF e
), removed AS (
    DELETE FROM signal_events e USING candidates c WHERE e.id = c.id
    RETURNING e.signal_id, e.kind, e.outage_start, e.occurred_at
), counted AS (
    UPDATE maintenance_status SET deleted_events = deleted_events + (SELECT count(*) FROM removed)
    WHERE singleton AND EXISTS (SELECT FROM removed)
)
` + archiveEventsSQL + countProgressSQL

// limitPingsSQL prunes detailed pings independently of the ordinary ring.
const limitPingsSQL = countPageSQL + `
        SELECT id FROM signal_events
        WHERE signal_id = p.id AND kind = 'ping'
        ORDER BY occurred_at DESC, id DESC OFFSET $2
    ) excess
    JOIN signal_events e ON e.id = excess.id
    WHERE NOT EXISTS (SELECT 1 FROM notification_deliveries n WHERE n.event_id = e.id)
      AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.event_id = e.id)
    LIMIT $3 FOR UPDATE OF e
), removed AS (
    DELETE FROM signal_events e USING candidates c WHERE e.id = c.id
    RETURNING e.signal_id, e.kind, e.outage_start, e.occurred_at
), counted AS (
    UPDATE maintenance_status SET deleted_events = deleted_events + (SELECT count(*) FROM removed),
        pruned_ping_events = pruned_ping_events + (SELECT count(*) FROM removed)
    WHERE singleton AND EXISTS (SELECT FROM removed)
)
` + countProgressSQL

// limitPausesSQL preserves closed intervals needed for uptime calculations.
const limitPausesSQL = countPageSQL + `
        SELECT id FROM signal_pauses
        WHERE signal_id = p.id AND ended_at IS NOT NULL
        ORDER BY ended_at DESC, id DESC OFFSET $2
    ) excess
    JOIN signal_pauses a ON a.id = excess.id
    LIMIT $3 FOR UPDATE OF a
), removed AS (
    DELETE FROM signal_pauses a USING candidates c WHERE a.id = c.id
    RETURNING a.signal_id, a.started_at, a.ended_at
), archived AS (
    INSERT INTO availability_archive(signal_id, kind, started_at, ended_at)
    SELECT signal_id, 'pause', started_at, ended_at FROM removed
    WHERE ended_at >= (SELECT now() - availability_window FROM maintenance_status WHERE singleton)
)
` + countProgressSQL

// limitRunsSQL leaves all running executions outside the completed history quota.
const limitRunsSQL = countPageSQL + `
        SELECT id FROM signal_runs
        WHERE signal_id = p.id AND finished_at IS NOT NULL
        ORDER BY finished_at DESC, id DESC OFFSET $2
    ) excess
    JOIN signal_runs r ON r.id = excess.id
    LIMIT $3 FOR UPDATE OF r
), removed AS (
    DELETE FROM signal_runs r USING candidates c WHERE r.id = c.id RETURNING r.id
)
` + countProgressSQL

// limitNotificationsSQL keeps pending and retrying deliveries outside the terminal quota.
const limitNotificationsSQL = countPageSQL + `
        SELECT id FROM notification_deliveries
        WHERE signal_id = p.id AND finished_at IS NOT NULL
        ORDER BY finished_at DESC, id DESC OFFSET $2
    ) excess
    JOIN notification_deliveries n ON n.id = excess.id
    LIMIT $3 FOR UPDATE OF n
), removed AS (
    DELETE FROM notification_deliveries n USING candidates c WHERE n.id = c.id RETURNING n.signal_id
), released AS (
    INSERT INTO history_queue(category, signal_id)
    SELECT DISTINCT category, signal_id FROM removed CROSS JOIN (VALUES ('events'), ('pings')) AS categories(category)
    ON CONFLICT DO NOTHING
), counted AS (
    UPDATE maintenance_status SET deleted_deliveries = deleted_deliveries + (SELECT count(*) FROM removed)
    WHERE singleton AND EXISTS (SELECT FROM removed)
)
` + countProgressSQL

// countHistorySteps schedules independent count sweeps alongside general housekeeping.
func (s *Store) countHistorySteps(ctx context.Context, conn *pgx.Conn) []retentionStep {
	policy := s.maintenancePolicy
	var steps []retentionStep
	add := func(category maintenance.Category, limit int, query string) {
		steps = append(steps, func() (bool, error) {
			started := time.Now()
			count, more, err := pruneQueued(ctx, conn, category, limit, retentionBatchSize, query)
			s.observeRetentionBatch(category, started, count, err)
			return more, err
		})
	}

	if policy.PingHistoryLimit == 0 {
		add(maintenance.Pings, 0, limitPingsSQL)
	}
	add(maintenance.Deliveries, policy.NotificationHistoryLimit, limitNotificationsSQL)
	add(maintenance.Events, policy.EventHistoryLimit, limitEventsSQL)
	add(maintenance.Runs, policy.RunHistoryLimit, limitRunsSQL)
	add(maintenance.Pauses, policy.PauseHistoryLimit, limitPausesSQL)
	return steps
}
