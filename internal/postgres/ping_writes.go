package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
)

// pingWrites holds aligned columns for independent ordinary pings with unique signal IDs.
type pingWrites struct {
	// ids contains the canonical locked signal IDs.
	ids []string
	// timestamps contains the report timestamp for each signal update and event.
	timestamps []time.Time
	// cronDue contains the next cron occurrence, or nil for interval schedules.
	cronDue []*time.Time
}

// newPingWrites reserves space for all potential fast-path reports.
func newPingWrites(capacity int) pingWrites {
	return pingWrites{
		ids:        make([]string, 0, capacity),
		timestamps: make([]time.Time, 0, capacity),
		cronDue:    make([]*time.Time, 0, capacity),
	}
}

// add calculates the next deadline before appending all three aligned columns.
func (w *pingWrites) add(id string, schedule signal.Schedule, now time.Time) error {
	nextDue, err := nextCronDue(schedule, now)
	if err != nil {
		return err
	}
	w.ids = append(w.ids, id)
	w.timestamps = append(w.timestamps, now)
	w.cronDue = append(w.cronDue, nextDue)
	return nil
}

// updateBatchSuccessSQL applies the same state transition as updateSignalSuccessSQL.
const updateBatchSuccessSQL = `
UPDATE signal_state AS s
SET last_ping = ping.occurred_at,
    schedule_anchor = NULL,
    cron_due = ping.cron_due,
    alerting = false,
    missing_since = NULL,
    last_failure_at = NULL,
    failure_reason = ''
FROM unnest($1::text[]::uuid[], $2::timestamptz[], $3::timestamptz[])
    AS ping(signal_id, occurred_at, cron_due)
WHERE s.id = ping.signal_id
`

// insertBatchPingSQL records ordinary activity without execution metadata or notification snapshots.
const insertBatchPingSQL = `
INSERT INTO signal_events (signal_id, kind, occurred_at)
SELECT ping.signal_id, 'ping', ping.occurred_at
FROM unnest($1::text[]::uuid[], $2::timestamptz[]) AS ping(signal_id, occurred_at)
`

// persist pipelines two set-based statements and verifies that every intended report was written.
func (w *pingWrites) persist(ctx context.Context, tx pgx.Tx) error {
	if len(w.ids) == 0 {
		return nil
	}

	var batch pgx.Batch
	// Separate statements let monitoring-start triggers finish before ordinary activity is inserted.
	batch.Queue(updateBatchSuccessSQL, w.ids, w.timestamps, w.cronDue)
	batch.Queue(insertBatchPingSQL, w.ids, w.timestamps)
	results := tx.SendBatch(ctx, &batch)
	for _, operation := range []string{"update signals", "insert ping events"} {
		tag, err := results.Exec()
		if err != nil {
			return errors.Join(err, results.Close())
		}
		if tag.RowsAffected() != int64(len(w.ids)) {
			err := fmt.Errorf("batch %s affected %d rows, expected %d", operation, tag.RowsAffected(), len(w.ids))
			return errors.Join(err, results.Close())
		}
	}
	return results.Close()
}
