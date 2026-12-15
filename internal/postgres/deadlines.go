package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// dueSignalsSQL limits each indexed candidate result and locks distinct signals in ID order.
const dueSignalsSQL = `
SELECT s.id FROM signals s
JOIN (
    (SELECT id FROM signal_state
     WHERE next_check_at <= $1
     ORDER BY next_check_at, id LIMIT $2)
    UNION
    (SELECT r.signal_id FROM signal_runs r JOIN signal_state s ON s.id = r.signal_id
     WHERE r.outcome = 'running' AND s.pause_mode = '' AND ` + runFailureDeadline + ` <= $1
     ORDER BY ` + runFailureDeadline + `, r.signal_id LIMIT $2)
    UNION
    (SELECT r.signal_id FROM signal_runs r JOIN signal_state s ON s.id = r.signal_id
     WHERE r.outcome = 'running' AND r.warned_at IS NULL AND s.pause_mode = '' AND r.warning_deadline <= $1
     ORDER BY r.warning_deadline, r.signal_id LIMIT $2)
    UNION
    (SELECT id FROM signal_state WHERE pause_mode = 'timed' AND pause_until <= $1
     ORDER BY pause_until LIMIT $2)
) due ON due.id = s.id
ORDER BY s.id
LIMIT $2
FOR UPDATE OF s
`

// nextSignalDeadlineSQL finds the next conservative schedule check or exact execution/pause deadline.
const nextSignalDeadlineSQL = `
SELECT min(deadline) FROM (
    (SELECT next_check_at AS deadline FROM signal_state
     WHERE next_check_at IS NOT NULL
     ORDER BY next_check_at LIMIT 1)
    UNION ALL
` + executionAndPauseDeadlinesSQL + `
) deadlines
`

// nextOverdueSignalDeadlineSQL measures real overdue work rather than early schedule checks.
const nextOverdueSignalDeadlineSQL = `
SELECT min(deadline) FROM (
    (SELECT min(schedule_deadline) AS deadline FROM signal_state
     WHERE next_check_at <= statement_timestamp())
    UNION ALL
` + executionAndPauseDeadlinesSQL + `
) deadlines
`

// executionAndPauseDeadlinesSQL finds the earliest eligible non-schedule deadlines.
const executionAndPauseDeadlinesSQL = `
    (SELECT ` + runFailureDeadline + ` AS deadline FROM signal_runs r JOIN signal_state s ON s.id = r.signal_id
     WHERE r.outcome = 'running' AND s.pause_mode = '' AND ` + runFailureDeadline + ` IS NOT NULL
     ORDER BY deadline LIMIT 1)
    UNION ALL
    (SELECT r.warning_deadline AS deadline FROM signal_runs r JOIN signal_state s ON s.id = r.signal_id
     WHERE r.outcome = 'running' AND r.warned_at IS NULL AND s.pause_mode = '' AND r.warning_deadline IS NOT NULL
     ORDER BY deadline LIMIT 1)
    UNION ALL
    (SELECT pause_until AS deadline FROM signal_state WHERE pause_mode = 'timed' AND pause_until IS NOT NULL
     ORDER BY pause_until LIMIT 1)
`

// refreshScheduleChecksSQL advances consumed checks after processing exact deadlines under the parent locks.
const refreshScheduleChecksSQL = `
UPDATE signal_state
SET next_check_at = schedule_deadline
WHERE id = ANY($1::uuid[])
  AND next_check_at <= $2
  AND next_check_at IS DISTINCT FROM schedule_deadline
`

// SetSchedulerBatchSize configures the candidate limit before starting scheduler workers.
func (s *Store) SetSchedulerBatchSize(size int) error {
	if size < 1 || size > signal.MaxSchedulerBatchSize {
		return fmt.Errorf("scheduler batch size must be between 1 and %d", signal.MaxSchedulerBatchSize)
	}
	s.schedulerBatchSize = size
	return nil
}

// MarkMissing processes one bounded batch of due signals and returns its committed candidate count.
func (s *Store) MarkMissing(ctx context.Context) (int, error) {
	var processed int
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		count, err := processDeadlineBatch(ctx, tx, time.Now().Truncate(time.Microsecond), s.schedulerBatchSize)
		processed = count
		return err
	})
	if err != nil {
		return 0, err
	}
	return processed, nil
}

// processDeadlineBatch locks candidates, evaluates exact deadlines and refreshes consumed checks.
func processDeadlineBatch(ctx context.Context, tx pgx.Tx, cutoff time.Time, batchSize int) (int, error) {
	rows, err := tx.Query(ctx, dueSignalsSQL, cutoff, batchSize)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[pgtype.UUID])
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}

	// A report may have postponed a candidate while we waited for its lock.
	ordinary, err := processOrdinaryDeadlines(ctx, tx, ids)
	if err != nil {
		return 0, err
	}
	if err := processComplexDeadlines(ctx, tx, ids, ordinary); err != nil {
		return 0, err
	}

	// Only refresh checks consumed by this batch. New deadlines remain eligible
	// for the next cycle if they elapsed while the transaction held its locks.
	if _, err := tx.Exec(ctx, refreshScheduleChecksSQL, pgtype.FlatArray[pgtype.UUID](ids), cutoff); err != nil {
		return 0, err
	}
	return len(ids), nil
}

// processComplexDeadlines retains execution and pause precedence for non-ordinary candidates.
func processComplexDeadlines(ctx context.Context, tx pgx.Tx, ids pgtype.FlatArray[pgtype.UUID], ordinary map[pgtype.UUID]struct{}) error {
	for _, id := range ids {
		if _, handled := ordinary[id]; handled {
			continue
		}
		state, err := readReportState(ctx, tx, id.String())
		if err != nil {
			return err
		}
		if err := processDeadlines(ctx, tx, &state, time.Now().Truncate(time.Microsecond)); err != nil {
			return err
		}
	}
	return nil
}

// NextSignalDeadline returns the earliest pending schedule check or execution/pause deadline.
func (s *Store) NextSignalDeadline(ctx context.Context) (time.Time, error) {
	return s.nextDeadline(ctx, nextSignalDeadlineSQL)
}

// nextDeadline reads the earliest pending signal or delivery deadline.
func (s *Store) nextDeadline(ctx context.Context, query string) (time.Time, error) {
	var deadline *time.Time
	if err := s.db.QueryRow(ctx, query).Scan(&deadline); err != nil {
		return time.Time{}, err
	}

	if deadline == nil {
		return time.Time{}, nil
	}

	return *deadline, nil
}
