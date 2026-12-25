package postgres

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/containeroo/echo/internal/ingestion"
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

// persist writes every authenticated group in the same statement as its state update.
func (w *pingWrites) persist(ctx context.Context, conn *pgx.Conn) error {
	if len(w.ids) == 0 {
		return nil
	}
	return writeRing(ctx, conn, batchPingSQL, w.events, w.ids, w.timestamps, w.cronDue, w.counts)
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

// pingWritesPool reuses transaction-local column buffers across batches.
var pingWritesPool sync.Pool

// acquirePingWrites obtains empty write columns with sufficient capacity.
func acquirePingWrites(capacity int) *pingWrites {
	if value := pingWritesPool.Get(); value != nil {
		writes := value.(*pingWrites)
		if cap(writes.ids) >= capacity {
			return writes
		}
	}

	writes := newPingWrites(capacity)

	return &writes
}

// releasePingWrites clears pointer-bearing columns before returning buffers to the pool.
func releasePingWrites(writes *pingWrites) {
	if cap(writes.ids) > ingestion.MaxBatchSize {
		return
	}

	clear(writes.cronDue)
	clear(writes.timestamps)

	writes.ids = writes.ids[:0]
	writes.timestamps = writes.timestamps[:0]
	writes.cronDue = writes.cronDue[:0]
	writes.counts = writes.counts[:0]
	writes.events = 0

	pingWritesPool.Put(writes)
}
