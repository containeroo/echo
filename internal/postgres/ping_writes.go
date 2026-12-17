package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/containeroo/echo/internal/signal"
)

// pingWrites holds aligned columns for ordinary ping groups with unique signal IDs.
type pingWrites struct {
	// ids contains the canonical locked signal IDs.
	ids pgtype.FlatArray[pgtype.UUID]
	// timestamps contains the shared processing timestamp for each signal and its events.
	timestamps []time.Time
	// cronDue contains the next cron occurrence, or nil for interval schedules.
	cronDue []*time.Time
	// counts holds the number of authenticated reports for each signal.
	counts []int32
	// events counts all intended ping history rows, not just distinct signals.
	events int
}

// newPingWrites reserves space for all potential fast-path reports.
func newPingWrites(capacity int) pingWrites {
	return pingWrites{
		ids:        make(pgtype.FlatArray[pgtype.UUID], 0, capacity),
		timestamps: make([]time.Time, 0, capacity),
		cronDue:    make([]*time.Time, 0, capacity),
		counts:     make([]int32, 0, capacity),
	}
}

// add calculates the next deadline and appends one group of authenticated ordinary reports.
func (w *pingWrites) add(id pgtype.UUID, schedule signal.Schedule, now time.Time, count int) error {
	nextDue, err := nextCronDue(schedule, now)
	if err != nil {
		return err
	}
	w.ids = append(w.ids, id)
	w.timestamps = append(w.timestamps, now)
	w.cronDue = append(w.cronDue, nextDue)
	w.counts = append(w.counts, int32(count))
	w.events += count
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
FROM unnest($1::uuid[], $2::timestamptz[], $3::timestamptz[])
    AS ping(signal_id, occurred_at, cron_due)
WHERE s.id = ping.signal_id
`

// insertBatchPingSQL records ordinary activity without execution metadata or notification snapshots.
const insertBatchPingSQL = `
INSERT INTO signal_events (signal_id, kind, occurred_at)
SELECT ping.signal_id, 'ping', ping.occurred_at
FROM unnest($1::uuid[], $2::timestamptz[], $3::integer[])
    AS ping(signal_id, occurred_at, reports)
CROSS JOIN LATERAL generate_series(1, ping.reports)
`

// persist pipelines two set-based statements and verifies that every intended report was written.
func (w *pingWrites) persist(ctx context.Context, conn *pgx.Conn) error {
	if len(w.ids) == 0 {
		return nil
	}

	var batch pgx.Batch
	// Separate statements let monitoring-start triggers finish before ordinary activity is inserted.
	batch.Queue(updateBatchSuccessSQL, w.ids, w.timestamps, w.cronDue)
	batch.Queue(insertBatchPingSQL, w.ids, w.timestamps, w.counts)
	return verifyPingBatch(conn.SendBatch(ctx, &batch), len(w.ids), w.events)
}

// verifyPingBatch checks both writes before the transaction can commit.
func verifyPingBatch(results pgx.BatchResults, signals, events int) error {
	if err := verifyPingWrite(results, "batch update signals", signals); err != nil {
		return errors.Join(err, results.Close())
	}
	if err := verifyPingWrite(results, "batch insert ping events", events); err != nil {
		return errors.Join(err, results.Close())
	}
	return results.Close()
}

// verifyPingWrite rejects incomplete state updates or history inserts before commit.
func verifyPingWrite(results pgx.BatchResults, operation string, expected int) error {
	tag, err := results.Exec()
	if err != nil {
		return err
	}
	return checkPingRows(operation, tag.RowsAffected(), expected)
}

// checkPingRows rejects a successful statement that silently skipped a required write.
func checkPingRows(operation string, affected int64, expected int) error {
	if affected != int64(expected) {
		return fmt.Errorf("%s affected %d rows, expected %d", operation, affected, expected)
	}
	return nil
}
