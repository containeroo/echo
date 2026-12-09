package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
)

// reportState is the lifecycle snapshot protected by the signal row lock.
type reportState struct {
	// id identifies the signal independently of its ping alias.
	id string
	// alerting identifies a persisted outage.
	alerting bool
	// schedule describes the current expected ping cadence.
	schedule signal.Schedule
	// maxRuntime is the configured runtime limit for newly started runs.
	maxRuntime time.Duration
	// due is the next scheduled check-in.
	due *time.Time
	// missingSince is the beginning of the current outage.
	missingSince *time.Time
	// lastFailure is the latest failed execution or deadline within an outage.
	lastFailure *time.Time
	// failureMessages controls retention of authenticated failure diagnostics.
	failureMessages bool
	// pauseMode selects how suspended monitoring resumes.
	pauseMode signal.PauseMode
	// pausedAt begins the current suspended interval.
	pausedAt *time.Time
	// pauseUntil is the timed resumption deadline.
	pauseUntil *time.Time
	// digest authenticates secured reports.
	digest []byte
}

// loadReportState locks one signal by permanent ID or, for incoming reports, by its alias.
func loadReportState(ctx context.Context, tx pgx.Tx, address string, aliases bool) (reportState, error) {
	var state reportState
	err := tx.QueryRow(ctx, `
SELECT id, alerting, expected_every_ns, grace_period_ns, cron, timezone,
       max_runtime_ns, ping_token_hash, missing_since, last_failure_at,
       pause_mode, paused_at, pause_until, failure_messages,
       (`+signalExpected+`)
FROM signals
WHERE id = $1 OR ($2 AND ping_alias = $1)
FOR UPDATE
`, address, aliases).Scan(
		&state.id, &state.alerting, (*int64)(&state.schedule.ExpectedEvery),
		(*int64)(&state.schedule.GracePeriod), &state.schedule.Cron, &state.schedule.Timezone,
		(*int64)(&state.maxRuntime), &state.digest, &state.missingSince, &state.lastFailure,
		&state.pauseMode, &state.pausedAt, &state.pauseUntil, &state.failureMessages, &state.due,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return reportState{}, signal.ErrUnknown
	}
	return state, err
}

// ReportExecution authenticates and serializes each report with schedule and runtime deadlines.
func (s *Store) ReportExecution(ctx context.Context, address, token string, report signal.RunReport) error {
	if err := report.Validate(); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		state, err := loadReportState(ctx, tx, address, true)
		if err != nil {
			return err
		}
		if !security.Matches(state.digest, token) {
			return signal.ErrUnauthorized
		}
		if !state.failureMessages {
			report.FailureMessage = ""
		}
		return applyRunReport(ctx, tx, &state, report, time.Now().Truncate(time.Microsecond))
	})
}

// applyRunReport advances timed pauses and expires runtimes before accepting a new execution report.
func applyRunReport(ctx context.Context, tx pgx.Tx, state *reportState, report signal.RunReport, now time.Time) error {
	if err := resumeExpiredPause(ctx, tx, state, now); err != nil {
		return err
	}
	if err := expireRuns(ctx, tx, state, now); err != nil {
		return err
	}
	run, err := findRun(ctx, tx, state.id, report)
	if err != nil {
		return err
	}
	if duplicateRunReport(run, report) {
		return nil
	}
	if state.pauseMode == signal.PauseUntilPing {
		if err := resumeSignal(ctx, tx, state, now); err != nil {
			return err
		}
	}
	if report.Action == signal.RunStart {
		return startRun(ctx, tx, state, report, now)
	}
	return completeRun(ctx, tx, state, run, report, now)
}

// duplicateRunReport recognizes retained terminal IDs and repeated starts.
func duplicateRunReport(run signal.Run, report signal.RunReport) bool {
	return run.ID != 0 && (run.Outcome != signal.RunRunning || report.Action == signal.RunStart)
}

// findRun finds an explicit run ID or the latest implicit execution.
func findRun(ctx context.Context, tx pgx.Tx, id string, report signal.RunReport) (signal.Run, error) {
	var r signal.Run
	err := tx.QueryRow(ctx, `
SELECT id, coalesce(run_id::text, ''), started_at, finished_at, deadline, exit_code, outcome
FROM signal_runs
WHERE signal_id = $1
AND (($2 <> '' AND run_id = nullif($2, '')::uuid)
  OR ($2 = '' AND run_id IS NULL))
ORDER BY id DESC LIMIT 1
`, id, report.ID).Scan(&r.ID, &r.RunID, &r.StartedAt, &r.FinishedAt, &r.Deadline, &r.ExitCode, &r.Outcome)
	if errors.Is(err, pgx.ErrNoRows) {
		return signal.Run{}, nil
	}
	if err != nil {
		return signal.Run{}, err
	}
	// A new implicit start can follow a terminal run. Unkeyed completions cannot deduplicate
	// successes, but a timed-out implicit run must not be restored by its late completion.
	if report.ID == "" && r.Outcome != signal.RunRunning && (report.Action == signal.RunStart || r.Outcome != signal.RunTimedOut) {
		return signal.Run{}, nil
	}
	return r, nil
}

// startRun records a start, snapshots its runtime limit and advances the schedule without restoring health.
func startRun(ctx context.Context, tx pgx.Tx, state *reportState, report signal.RunReport, now time.Time) error {
	if err := recordScheduleBreach(ctx, tx, state, now); err != nil {
		return err
	}
	var deadline *time.Time
	if state.maxRuntime > 0 {
		at := now.Add(state.maxRuntime)
		deadline = &at
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO signal_runs (signal_id, run_id, started_at, deadline, outcome)
VALUES ($1, nullif($2, '')::uuid, $3, $4, 'running')
`, state.id, report.ID, now, deadline); err != nil {
		return err
	}
	next, err := nextCronDue(state.schedule, now)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
UPDATE signals SET schedule_anchor = $2, cron_due = $3,
    armed_at = coalesce(armed_at, $2)
WHERE id = $1
`, state.id, now, next)
	return err
}

// completeRun records an outcome even if the sender did not send a start report.
func completeRun(ctx context.Context, tx pgx.Tx, state *reportState, run signal.Run, report signal.RunReport, now time.Time) error {
	outcome := signal.RunSucceeded
	if report.Action == signal.RunFailure {
		outcome = signal.RunFailed
	}
	if err := persistCompletion(ctx, tx, state.id, run.ID, report, outcome, now); err != nil {
		return err
	}
	if state.pauseMode != "" {
		return recordPausedCompletion(ctx, tx, state, report, now)
	}
	if outcome == signal.RunFailed {
		if report.ExitCode == nil && run.ID == 0 {
			return reportFailure(ctx, tx, state.id, state.alerting, state.schedule, state.due, now, report.FailureMessage)
		}
		if err := recordScheduleBreach(ctx, tx, state, now); err != nil {
			return err
		}
		return failSignalWithMessage(ctx, tx, state.id, state.alerting, now, now, report.FailureReason(), report.FailureMessage)
	}
	if run.StartedAt == nil {
		return reportSuccess(ctx, tx, state.id, state.alerting, state.schedule, state.due, now, state.missingSince)
	}
	return completeStartedRun(ctx, tx, state, *run.StartedAt, now)
}

// persistCompletion inserts an uncorrelated terminal run or finishes an existing run.
func persistCompletion(ctx context.Context, tx pgx.Tx, id string, rowID int64, report signal.RunReport, outcome signal.RunOutcome, now time.Time) error {
	if rowID == 0 {
		_, err := tx.Exec(ctx, `
INSERT INTO signal_runs (signal_id, run_id, finished_at, exit_code, outcome, failure_message)
VALUES ($1, nullif($2, '')::uuid, $3, $4, $5, $6)
`, id, report.ID, now, report.ExitCode, outcome, report.FailureMessage)
		return err
	}
	_, err := tx.Exec(ctx, `
UPDATE signal_runs SET finished_at = $2, exit_code = $3, outcome = $4, failure_message = $5 WHERE id = $1
`, rowID, now, report.ExitCode, outcome, report.FailureMessage)
	return err
}

// completeStartedRun preserves the start-based schedule and only restores a sufficiently recent execution.
func completeStartedRun(ctx context.Context, tx pgx.Tx, state *reportState, started, now time.Time) error {
	if err := recordScheduleBreach(ctx, tx, state, now); err != nil {
		return err
	}
	if state.alerting && state.schedule.StatusDue(state.due, now) != signal.Missing && canRestoreRun(started, state.missingSince, state.lastFailure) {
		if _, err := tx.Exec(ctx, `
UPDATE signals SET last_ping = $2, alerting = false, missing_since = NULL, last_failure_at = NULL, failure_reason = '' WHERE id = $1
`, state.id, now); err != nil {
			return err
		}
		return recordEvent(ctx, tx, state.id, signal.EventRestored, "Successful execution", now, state.missingSince)
	}
	if _, err := tx.Exec(ctx, `UPDATE signals SET last_ping = $2 WHERE id = $1`, state.id, now); err != nil {
		return err
	}
	return recordEvent(ctx, tx, state.id, signal.EventPing, "Successful execution", now, nil)
}

// canRestoreRun prevents an execution started before a failure from concealing that failure.
func canRestoreRun(started time.Time, missingSince, lastFailure *time.Time) bool {
	return (missingSince == nil || started.After(*missingSince)) && (lastFailure == nil || started.After(*lastFailure))
}

// processDeadlines records schedule and runtime breaches without creating duplicate missing transitions.
func processDeadlines(ctx context.Context, tx pgx.Tx, state *reportState, now time.Time) error {
	if err := resumeExpiredPause(ctx, tx, state, now); err != nil {
		return err
	}
	if err := expireRuns(ctx, tx, state, now); err != nil {
		return err
	}
	return recordScheduleBreach(ctx, tx, state, now)
}

// recordScheduleBreach records a missed expected ping once, at the end of grace.
func recordScheduleBreach(ctx context.Context, tx pgx.Tx, state *reportState, now time.Time) error {
	if state.pauseMode != "" || !shouldRecordMissingOnPing(state.alerting, state.schedule, state.due, now) {
		return nil
	}
	at := state.due.Add(state.schedule.GracePeriod)
	if _, err := tx.Exec(ctx, `
UPDATE signals SET alerting = true, missing_since = $2, last_failure_at = $2, failure_reason = 'Ping deadline exceeded' WHERE id = $1
`, state.id, at); err != nil {
		return err
	}
	state.alerting, state.missingSince, state.lastFailure = true, &at, &at
	return recordEvent(ctx, tx, state.id, signal.EventMissing, "Ping deadline exceeded", at, nil)
}

// expireRuns marks every overdue execution terminal and records the outage using the earliest breach.
func expireRuns(ctx context.Context, tx pgx.Tx, state *reportState, now time.Time) error {
	if state.pauseMode != "" {
		return nil
	}
	return expireActiveRuns(ctx, tx, state, now)
}

// expireActiveRuns processes overdue runtimes only when monitoring is enabled.
func expireActiveRuns(ctx context.Context, tx pgx.Tx, state *reportState, now time.Time) error {
	var first, latest *time.Time
	err := tx.QueryRow(ctx, `
WITH expired AS (
    UPDATE signal_runs SET finished_at = deadline, outcome = 'timed_out'
    WHERE signal_id = $1 AND outcome = 'running' AND deadline <= $2
    RETURNING deadline
)
SELECT min(deadline), max(deadline) FROM expired
`, state.id, now).Scan(&first, &latest)
	if err != nil || first == nil {
		return err
	}
	if state.due != nil && !state.due.Add(state.schedule.GracePeriod).After(*first) {
		if err := recordScheduleBreach(ctx, tx, state, now); err != nil {
			return err
		}
	}
	if err := failSignal(ctx, tx, state.id, state.alerting, now, *first, "Runtime exceeded"); err != nil {
		return err
	}
	if !state.alerting {
		state.alerting, state.missingSince = true, first
	}
	// A batch can contain multiple expired executions; recovery must follow the latest breach.
	if state.lastFailure == nil || latest.After(*state.lastFailure) {
		state.lastFailure = latest
	}
	_, err = tx.Exec(ctx, `UPDATE signals SET last_failure_at = greatest(last_failure_at, $2) WHERE id = $1`, state.id, latest)
	return err
}
