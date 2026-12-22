package postgres

import (
	"context"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/jackc/pgx/v5"
)

// countPageSQL resumes the category after the last committed signal page.
const countPageSQL = `
WITH page AS MATERIALIZED (
    SELECT id FROM signals
    WHERE id >= coalesce((SELECT last_signal FROM history_cursors WHERE category = $1),
                        '00000000-0000-0000-0000-000000000000'::uuid)
    AND id IS DISTINCT FROM (SELECT last_signal FROM history_cursors WHERE category = $1)
    ORDER BY id LIMIT $2
), candidates AS (
    SELECT excess.id FROM page p
    CROSS JOIN LATERAL (
`

// countProgressSQL commits the cursor together with the deletions. A full batch
// repeats the page to drain large backlogs before advancing to the next page.
const countProgressSQL = `
, progress AS (
    SELECT count(*) AS deleted, (SELECT id FROM page ORDER BY id DESC LIMIT 1) AS last_signal
    FROM removed
), saved AS (
    INSERT INTO history_cursors (category, last_signal)
    SELECT $1, last_signal FROM progress WHERE deleted < $4
    ON CONFLICT (category) DO UPDATE SET last_signal = excluded.last_signal
)
SELECT deleted, last_signal IS NOT NULL FROM progress
`

// countCoverageSQL prevents availability from assuming deleted intervals were healthy.
const countCoverageSQL = `
, coverage AS (
    UPDATE signal_state s SET history_since = boundary.since
    FROM (SELECT signal_id, max(at) AS since FROM removed GROUP BY signal_id) boundary
    WHERE s.id = boundary.signal_id AND s.history_since < boundary.since
)
`

// limitEventsSQL counts protected events among the newest rows but never removes them.
const limitEventsSQL = countPageSQL + `
        SELECT id FROM signal_events
        WHERE signal_id = p.id AND kind <> 'ping'
        ORDER BY occurred_at DESC, id DESC OFFSET $3
    ) excess
    JOIN signal_events e ON e.id = excess.id
    WHERE NOT EXISTS (SELECT 1 FROM notification_deliveries n WHERE n.event_id = e.id)
      AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.event_id = e.id)
    LIMIT $4 FOR UPDATE OF e SKIP LOCKED
), removed AS (
    DELETE FROM signal_events e USING candidates c WHERE e.id = c.id
    RETURNING e.signal_id, e.occurred_at AS at
), counted AS (
    UPDATE maintenance_status SET deleted_events = deleted_events + (SELECT count(*) FROM removed)
    WHERE singleton AND EXISTS (SELECT FROM removed)
)
` + countCoverageSQL + countProgressSQL

// limitPausesSQL retains open pauses and trims coverage at the newest discarded end.
const limitPausesSQL = countPageSQL + `
        SELECT id FROM signal_pauses
        WHERE signal_id = p.id AND ended_at IS NOT NULL
        ORDER BY ended_at DESC, id DESC OFFSET $3
    ) excess
    JOIN signal_pauses a ON a.id = excess.id
    LIMIT $4 FOR UPDATE OF a SKIP LOCKED
), removed AS (
    DELETE FROM signal_pauses a USING candidates c WHERE a.id = c.id
    RETURNING a.signal_id, a.ended_at AS at
)
` + countCoverageSQL + countProgressSQL

// limitRunsSQL leaves all running executions outside the completed history quota.
const limitRunsSQL = countPageSQL + `
        SELECT id FROM signal_runs
        WHERE signal_id = p.id AND finished_at IS NOT NULL
        ORDER BY finished_at DESC, id DESC OFFSET $3
    ) excess
    JOIN signal_runs r ON r.id = excess.id
    LIMIT $4 FOR UPDATE OF r SKIP LOCKED
), removed AS (
    DELETE FROM signal_runs r USING candidates c WHERE r.id = c.id RETURNING r.id
)
` + countProgressSQL

// limitNotificationsSQL keeps pending and retrying deliveries outside the terminal quota.
const limitNotificationsSQL = countPageSQL + `
        SELECT id FROM notification_deliveries
        WHERE signal_id = p.id AND finished_at IS NOT NULL
        ORDER BY finished_at DESC, id DESC OFFSET $3
    ) excess
    JOIN notification_deliveries n ON n.id = excess.id
    LIMIT $4 FOR UPDATE OF n SKIP LOCKED
), removed AS (
    DELETE FROM notification_deliveries n USING candidates c WHERE n.id = c.id RETURNING n.id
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
		if limit == 0 {
			return
		}
		steps = append(steps, func() (bool, error) {
			started := time.Now()
			var count int64
			var more bool
			err := conn.QueryRow(ctx, query, string(category), pingRetentionSignalsPerBatch, limit, retentionBatchSize).Scan(&count, &more)
			s.observeRetentionBatch(category, started, count, err)
			return more, err
		})
	}

	add(maintenance.Deliveries, policy.NotificationHistoryLimit, limitNotificationsSQL)
	add(maintenance.Events, policy.EventHistoryLimit, limitEventsSQL)
	add(maintenance.Runs, policy.RunHistoryLimit, limitRunsSQL)
	add(maintenance.Pauses, policy.PauseHistoryLimit, limitPausesSQL)
	return steps
}
