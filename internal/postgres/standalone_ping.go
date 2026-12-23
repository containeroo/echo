package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

// tryStandaloneSuccess batches a success that needs neither execution correlation nor lifecycle transitions.
func tryStandaloneSuccess(ctx context.Context, tx pgx.Tx, state *reportState, report protocol.RunReport, now time.Time) (bool, error) {
	if !standaloneSuccessEligible(state, report, now) {
		return false, nil
	}

	available, err := canRecordStandaloneSuccess(ctx, tx, state.id)
	if err != nil || !available {
		return false, err
	}

	if err := batchStandaloneSuccess(ctx, tx, state, report, now); err != nil {
		return true, err
	}
	return true, recordMetrics(ctx, tx, state, report.Metrics, now)
}

// standaloneSuccessEligible excludes reports that may change health or resume monitoring.
func standaloneSuccessEligible(state *reportState, report protocol.RunReport, now time.Time) bool {
	return report.Action == protocol.RunSuccess && report.ID == "" &&
		ordinarySuccessEligible(state.alerting, state.pauseMode, state.schedule, state.due, now)
}

// ordinarySuccessEligible rejects health transitions before ordinary success writes.
func ordinarySuccessEligible(alerting bool, pauseMode signal.PauseMode, schedule signal.Schedule, due *time.Time, now time.Time) bool {
	return pauseMode == "" && !alerting && !shouldRecordMissingOnPing(alerting, schedule, due, now)
}

// canRecordStandaloneSuccess checks for active executions and retained implicit expiry before accepting a standalone success.
func canRecordStandaloneSuccess(ctx context.Context, tx pgx.Tx, id string) (bool, error) {
	// Read after acquiring the signal lock: a concurrent start may have committed while we waited.
	// Even disabled runtime limits cannot rule out active runs with previously snapshotted deadlines.
	var available bool
	err := tx.QueryRow(ctx, standaloneEligibilitySQL, id).Scan(&available)
	return available, err
}

// standaloneEligibilitySQL checks execution correlation while the signal row is locked.
const standaloneEligibilitySQL = `
SELECT ` + standaloneEligibility + `
FROM (VALUES ($1::uuid)) AS signals(id)
`

// standaloneEligibility excludes active executions and retained implicit expiries for signals.id.
const standaloneEligibility = `
NOT EXISTS (
    SELECT 1
    FROM signal_runs
    WHERE signal_id = signals.id
      AND outcome = 'running'
) AND coalesce((
    SELECT outcome IN ('success', 'failed')
    FROM signal_runs
    WHERE signal_id = signals.id
      AND run_id IS NULL
    ORDER BY id DESC
    LIMIT 1
), true)
`

// batchStandaloneSuccess persists a success using the normal lifecycle statements.
func batchStandaloneSuccess(ctx context.Context, tx pgx.Tx, state *reportState, report protocol.RunReport, now time.Time) error {
	nextDue, err := nextCronDue(state.schedule, now)
	if err != nil {
		return err
	}

	if report.ExitCode == nil && report.ExecutionSummary == "" {
		return writeRing(ctx, tx, singlePingSQL, 1, state.id, now, nextDue)
	}

	var batch pgx.Batch
	// Keep statement order so the first-ping trigger records monitoring start before the ping event.
	if report.ExitCode != nil {
		batch.Queue(insertRunCompletionSQL, state.id, report.ID, now, report.ExitCode, signal.RunSucceeded, report.FailureMessage, report.ExecutionSummary)
	}
	batch.Queue(updateSignalSuccessSQL, state.id, now, nextDue)
	batch.Queue(insertSignalEventSQL, state.id, signal.EventPing, now, "", nil, "", report.ExecutionSummary)

	results := tx.SendBatch(ctx, &batch)
	if report.ExitCode != nil {
		if err := verifyPingWrite(results, "insert run completion", 1); err != nil {
			return errors.Join(err, results.Close())
		}
	}
	return verifyPingBatch(results, 1, 1)
}
