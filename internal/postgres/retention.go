package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// retentionBatchSize limits the number of primary records changed in one pruning transaction.
const retentionBatchSize = 1000

// detailedPingBatchSize limits detailed ping event deletions independently of lifecycle history.
const detailedPingBatchSize = 4000

// retentionSignalsPerBatch limits how many signals each count-based sweep checks per query.
const retentionSignalsPerBatch = 100

// retentionWorkBudget limits cooperative work before yielding to the next scheduled pass.
const retentionWorkBudget = 10 * time.Second

// retentionBatchDelay gives foreground traffic time between independently committed deletes.
const retentionBatchDelay = 2 * time.Millisecond

// retentionStep performs one bounded batch and reports whether its category has more work.
type retentionStep func() (bool, error)

// retentionResult reports pending work separately for the two maintenance schedules.
type retentionResult struct {
	// pendingGeneral counts incomplete general sweeps.
	pendingGeneral int
	// pingMore keeps the detailed event sweep on its short retry interval.
	pingMore bool
	// pingDeleted prevents backoff after a productive sweep.
	pingDeleted bool
}

// retentionWork tracks categories that have not completed their bounded work.
type retentionWork struct {
	// remaining counts categories still requiring another turn or retry.
	remaining int
}

// track marks a category complete only after a successful final step.
func (w *retentionWork) track(step retentionStep) retentionStep {
	w.remaining++
	return func() (bool, error) {
		more, err := step()
		if !more && err == nil {
			w.remaining--
		}
		return more, err
	}
}

// pruneHistory shares a cooperative work budget between the independently due schedules.
func (s *Store) pruneHistory(ctx context.Context, conn *pgx.Conn, now time.Time, due maintenanceDue) (retentionResult, error) {
	var general, pings retentionWork
	var result retentionResult
	var steps []retentionStep

	if due.general {
		generalSteps, err := s.generalRetentionSteps(ctx, conn, now)
		if err != nil {
			return retentionResult{pendingGeneral: 1, pingMore: due.pings}, err
		}
		for _, step := range generalSteps {
			steps = append(steps, general.track(step))
		}
	}

	if due.pings {
		steps = append(steps, pings.track(s.detailedPingStep(ctx, conn, s.maintenancePolicy.PingHistoryLimit, &result.pingDeleted)))
	}

	delay := retentionBatchDelay
	if due.catchingUp {
		delay /= 2
	}

	err := runRetentionSteps(ctx, steps, now.Add(retentionWorkBudget), delay)

	result.pendingGeneral = general.remaining
	result.pingMore = pings.remaining > 0

	return result, err
}

// generalRetentionSteps prepares independent system tasks and targeted history cleanup.
func (s *Store) generalRetentionSteps(ctx context.Context, conn *pgx.Conn, now time.Time) ([]retentionStep, error) {
	var sessions, daily bool
	err := conn.QueryRow(ctx, `
SELECT session_after <= now(), reconcile_after <= now() FROM maintenance_status WHERE singleton
`).Scan(&sessions, &daily)
	if err != nil {
		return nil, err
	}
	var steps []retentionStep
	if sessions {
		steps = append(steps, s.sessionHistoryStep(ctx, conn, now.UnixNano()))
	}
	if daily {
		steps = append(steps, reconcileStep(ctx, conn), expireAvailabilityStep(ctx, conn))
	}
	return append(steps, s.countHistorySteps(ctx, conn)...), nil
}

// runRetentionSteps yields between batches and gives every category a turn before repeating.
func runRetentionSteps(ctx context.Context, steps []retentionStep, deadline time.Time, delay time.Duration) error {
	firstRound := len(steps)
	var failures error

	for len(steps) > 0 {
		if err := ctx.Err(); err != nil {
			return errors.Join(failures, err)
		}

		if firstRound <= 0 && time.Now().After(deadline) {
			return failures
		}

		step := steps[0]
		steps = steps[1:]

		firstRound--

		more, err := step()
		if err != nil {
			failures = errors.Join(failures, retentionFailure(err))
		}

		if err == nil && more {
			steps = append(steps, step)
		}

		if !waitRetentionBatch(ctx, delay) {
			return errors.Join(failures, ctx.Err())
		}
	}

	return failures
}

// retentionFailure leaves transient contention for a later pass without marking cleanup failed.
func retentionFailure(err error) error {
	if retentionContended(err) {
		return nil
	}
	return err
}

// retentionContended recognizes short database lock and statement deadlines as deferred work.
func retentionContended(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "55P03" || pgErr.Code == "57014" || pgErr.Code == "40P01")
}

// waitRetentionBatch allows cancellation during the maintenance throttle interval.
func waitRetentionBatch(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// detailedPingStep handles detailed reports outside the ordinary ping ring.
func (s *Store) detailedPingStep(ctx context.Context, conn *pgx.Conn, limit int, removed *bool) retentionStep {
	return func() (bool, error) {
		started := time.Now()
		count, end, err := pruneDetailedPingBatch(ctx, conn, limit)
		s.observeRetentionBatch(maintenance.Pings, started, count, err)
		*removed = *removed || count > 0
		return !end, err
	}
}

// pruneDetailedPingBatch commits detailed ping pruning and the cumulative counter together.
func pruneDetailedPingBatch(ctx context.Context, conn *pgx.Conn, limit int) (int64, bool, error) {
	count, more, err := pruneQueued(ctx, conn, maintenance.Pings, limit, detailedPingBatchSize, limitPingsSQL)
	return count, !more, err
}

// pruneSessionsBatch removes expired sessions and records progress in one transaction.
func pruneSessionsBatch(ctx context.Context, conn *pgx.Conn, cutoff int64) (int64, error) {
	var count int64
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
WITH candidates AS (
    SELECT token_hash FROM sessions WHERE expires_at <= $1
    ORDER BY expires_at, token_hash LIMIT $2 FOR UPDATE SKIP LOCKED
)
DELETE FROM sessions s USING candidates c WHERE s.token_hash = c.token_hash
`, cutoff, retentionBatchSize)
		if err != nil {
			return err
		}

		count = tag.RowsAffected()
		if count == 0 {
			return nil
		}

		_, err = tx.Exec(ctx, `
UPDATE maintenance_status
SET deleted_sessions = deleted_sessions + $1
WHERE singleton
`, count)
		return err
	})
	if err != nil {
		return 0, err
	}

	return count, nil
}

// sessionHistoryStep observes committed session deletions like other retention categories.
func (s *Store) sessionHistoryStep(ctx context.Context, conn *pgx.Conn, cutoff int64) retentionStep {
	return func() (bool, error) {
		started := time.Now()

		count, err := pruneSessionsBatch(ctx, conn, cutoff)

		s.observeRetentionBatch(maintenance.Sessions, started, count, err)

		return count > 0, err
	}
}

// observeRetentionBatch records only committed primary records and classifies deferred work.
func (s *Store) observeRetentionBatch(category maintenance.Category, started time.Time, count int64, err error) {
	if s.maintenanceObserver == nil {
		return
	}

	outcome := maintenance.Success

	if err != nil {
		outcome = maintenance.Error
		count = 0
		if retentionContended(err) {
			outcome = maintenance.Deferred
		}
	}

	s.maintenanceObserver.ObserveBatch(category, outcome, count, time.Since(started))
}
