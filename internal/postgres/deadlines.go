package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// deadlineBatchSize bounds the number of distinct signals locked in one scheduler transaction.
const deadlineBatchSize = 100

// dueSignalsSQL limits each indexed candidate result and locks distinct signals in ID order.
const dueSignalsSQL = `
SELECT s.id FROM signals s
JOIN (
    (SELECT id FROM signal_state
     WHERE NOT alerting AND pause_mode = '' AND schedule_deadline IS NOT NULL AND schedule_deadline <= $1
     ORDER BY schedule_deadline, id LIMIT $2)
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

// nextSignalDeadlineSQL finds the first eligible entry of each deadline index for the scheduler and lag metric.
const nextSignalDeadlineSQL = `
SELECT min(deadline) FROM (
    (SELECT schedule_deadline AS deadline FROM signal_state
     WHERE NOT alerting AND pause_mode = '' AND schedule_deadline IS NOT NULL
     ORDER BY schedule_deadline LIMIT 1)
    UNION ALL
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
) deadlines
`

// MarkMissing processes one bounded batch of due signals and returns its committed candidate count.
func (s *Store) MarkMissing(ctx context.Context) (int, error) {
	var processed int
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, dueSignalsSQL, time.Now(), deadlineBatchSize)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		// A report may have postponed a candidate while we waited for its lock.
		for _, id := range ids {
			state, err := readReportState(ctx, tx, id)
			if err != nil {
				return err
			}
			if err := processDeadlines(ctx, tx, &state, time.Now().Truncate(time.Microsecond)); err != nil {
				return err
			}
		}
		processed = len(ids)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return processed, nil
}

// NextSignalDeadline returns the earliest pending schedule or execution deadline.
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
