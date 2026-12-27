package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

// synchronousConcurrencyMultiplier allows bounded waiting beyond the pool capacity.
const synchronousConcurrencyMultiplier = 4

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
	// runtimeWarning is the warning threshold for newly started runs.
	runtimeWarning time.Duration
	// heartbeatTimeout is the liveness timeout for newly started runs.
	heartbeatTimeout time.Duration
	// progressTimeout is the explicit progress timeout for newly started runs.
	progressTimeout time.Duration
	// degradation is the policy for completed runtime detection.
	degradation signal.DegradationPolicy
	// due is the next scheduled check-in.
	due *time.Time
	// missingSince is the beginning of the current outage.
	missingSince *time.Time
	// lastFailure is the latest failed execution or deadline within an outage.
	lastFailure *time.Time
	// failureMessages controls retention of authenticated failure diagnostics.
	failureMessages bool
	// successSummaries controls retention of authenticated successful summaries.
	successSummaries bool
	// pauseMode selects how suspended monitoring resumes.
	pauseMode signal.PauseMode
	// pausedAt begins the current suspended interval.
	pausedAt *time.Time
	// pauseUntil is the timed resumption deadline.
	pauseUntil *time.Time
	// digest authenticates secured reports.
	digest []byte
}

// reportStateColumns selects the lifecycle snapshot for individual reports.
const reportStateColumns = `
id, alerting, expected_every_ns, grace_period_ns, cron, timezone,
       max_runtime_ns, ping_token_hash, missing_since, last_failure_at,
       pause_mode, paused_at, pause_until, failure_messages, success_summaries, runtime_warning_ns, heartbeat_timeout_ns, progress_timeout_ns,
       degradation_percent, degradation_minimum_ns, degradation_consecutive,
       (` + signalExpected + `)`

// loadReportState locks one signal by permanent ID or, for incoming reports, by its alias.
func loadReportState(ctx context.Context, tx pgx.Tx, address string, aliases bool) (reportState, error) {
	var id string
	err := tx.QueryRow(ctx, `
SELECT id
FROM signals
WHERE id = $1::text::uuid OR ($2 AND ping_alias = $3)
FOR UPDATE
`, signalIDParameter(address), aliases, address).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return reportState{}, signal.ErrUnknown
	}
	if err != nil {
		return reportState{}, err
	}
	return readReportState(ctx, tx, id)
}

// readReportState reads a fresh snapshot after the caller has locked the configuration row.
func readReportState(ctx context.Context, tx pgx.Tx, id string) (reportState, error) {
	return scanReportState(tx.QueryRow(ctx, `SELECT `+reportStateColumns+`
FROM signals JOIN signal_state USING (id)
WHERE id = $1
`, id))
}

// scanReportState decodes a locked lifecycle snapshot.
func scanReportState(row pgx.Row) (reportState, error) {
	var state reportState
	err := row.Scan(
		&state.id, &state.alerting, (*int64)(&state.schedule.ExpectedEvery),
		(*int64)(&state.schedule.GracePeriod), &state.schedule.Cron, &state.schedule.Timezone,
		(*int64)(&state.maxRuntime), &state.digest, &state.missingSince, &state.lastFailure,
		&state.pauseMode, &state.pausedAt, &state.pauseUntil, &state.failureMessages, &state.successSummaries,
		(*int64)(&state.runtimeWarning), (*int64)(&state.heartbeatTimeout), (*int64)(&state.progressTimeout),
		&state.degradation.Percent, (*int64)(&state.degradation.Minimum), &state.degradation.Consecutive, &state.due,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return reportState{}, signal.ErrUnknown
	}
	return state, err
}

// ReportExecution authenticates and serializes each report with schedule and runtime deadlines.
func (s *Store) ReportExecution(ctx context.Context, address, token string, report protocol.RunReport) error {
	if err := report.Validate(); err != nil {
		return err
	}
	if err := s.admitSynchronousReport(ctx); err != nil {
		return err
	}
	defer func() { <-s.synchronousReports }()

	return s.reportExecution(ctx, address, token, report)
}

// admitSynchronousReport reserves capacity without waiting for a database connection.
func (s *Store) admitSynchronousReport(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	select {
	case s.synchronousReports <- struct{}{}:
		return nil
	default:
		return ingestion.ErrUnavailable
	}
}

// reportExecution persists a validated report with admission managed by the caller.
func (s *Store) reportExecution(ctx context.Context, address, token string, report protocol.RunReport) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		state, err := loadReportState(ctx, tx, address, true)
		if err != nil {
			return err
		}
		if !security.Matches(state.digest, token) {
			return signal.ErrUnauthorized
		}
		if err := s.admitReport(ctx, tx, state.id); err != nil {
			return err
		}
		if !state.failureMessages {
			report.FailureMessage = ""
		}
		if !state.successSummaries {
			report.ExecutionSummary = ""
		}
		return applyRunReport(ctx, tx, &state, report, time.Now().Truncate(time.Microsecond))
	})
}

// applyRunReport advances timed pauses and expires runtimes before accepting a new execution report.
func applyRunReport(ctx context.Context, tx pgx.Tx, state *reportState, report protocol.RunReport, now time.Time) error {
	if handled, err := tryStandaloneSuccess(ctx, tx, state, report, now); handled || err != nil {
		return err
	}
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
	if report.Action.IsUpdate() {
		return updateRunProgress(ctx, tx, run, report, now)
	}
	if duplicateRunReport(run, report) {
		return nil
	}
	if state.pauseMode == signal.PauseUntilPing {
		if err := resumeSignal(ctx, tx, state, now); err != nil {
			return err
		}
	}
	if report.Action == protocol.RunStart {
		return startRun(ctx, tx, state, report, now)
	}
	if err := completeRun(ctx, tx, state, run, report, now); err != nil {
		return err
	}
	return recordMetrics(ctx, tx, state, report.Metrics, now)
}

// duplicateRunReport recognizes retained terminal IDs and repeated starts.
func duplicateRunReport(run signal.Run, report protocol.RunReport) bool {
	return run.ID != 0 && (run.Outcome != signal.RunRunning || report.Action == protocol.RunStart)
}

// runLookupSQL selects the fields needed to correlate an incoming execution report.
const runLookupSQL = `
SELECT id, coalesce(run_id::text, ''), started_at, finished_at, deadline, exit_code, outcome
FROM signal_runs
WHERE signal_id = $1
`

// findRun finds an explicit run ID or the latest implicit execution using its dedicated index.
func findRun(ctx context.Context, tx pgx.Tx, id string, report protocol.RunReport) (signal.Run, error) {
	var r signal.Run
	err := lookupRun(ctx, tx, id, report.ID).Scan(&r.ID, &r.RunID, &r.StartedAt, &r.FinishedAt, &r.Deadline, &r.ExitCode, &r.Outcome)
	if errors.Is(err, pgx.ErrNoRows) {
		return signal.Run{}, nil
	}
	if err != nil {
		return signal.Run{}, err
	}
	// A new implicit start can follow a terminal run. Unkeyed completions cannot deduplicate
	// successes, but a timed-out implicit run must not be restored by its late completion.
	if report.ID == "" && r.Outcome != signal.RunRunning && (report.Action == protocol.RunStart || !r.Outcome.IsExpired()) {
		return signal.Run{}, nil
	}
	return r, nil
}

// lookupRun separates implicit and explicit reports so both partial indexes are usable.
func lookupRun(ctx context.Context, tx pgx.Tx, id, runID string) pgx.Row {
	if runID == "" {
		return tx.QueryRow(ctx, runLookupSQL+`AND run_id IS NULL ORDER BY id DESC LIMIT 1`, id)
	}
	return tx.QueryRow(ctx, runLookupSQL+`AND run_id = $2::uuid`, id, runID)
}

// startRun records a start, snapshots its runtime limit and advances the schedule without restoring health.
func startRun(ctx context.Context, tx pgx.Tx, state *reportState, report protocol.RunReport, now time.Time) error {
	if report.ID == "" && (state.heartbeatTimeout > 0 || state.progressTimeout > 0) {
		return protocol.ErrInvalidRun
	}
	if err := recordScheduleBreach(ctx, tx, state, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO signal_runs (signal_id, run_id, started_at, deadline, outcome,
    warning_deadline, heartbeat_deadline, progress_deadline, heartbeat_timeout_ns, progress_timeout_ns)
VALUES ($1, nullif($2, '')::uuid, $3, $4, 'running', $5, $6, $7, $8, $9)
`, state.id, report.ID, now, executionDeadline(now, state.maxRuntime),
		executionDeadline(now, state.runtimeWarning), executionDeadline(now, state.heartbeatTimeout),
		executionDeadline(now, state.progressTimeout), state.heartbeatTimeout.Nanoseconds(), state.progressTimeout.Nanoseconds()); err != nil {
		return err
	}
	next, err := nextCronDue(state.schedule, now)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
UPDATE signal_state SET schedule_anchor = $2, cron_due = $3,
    armed_at = coalesce(armed_at, $2)
WHERE id = $1
`, state.id, now, next)
	return err
}

// completeRun records actual execution outcomes and ordinary report activity.
func completeRun(ctx context.Context, tx pgx.Tx, state *reportState, run signal.Run, report protocol.RunReport, now time.Time) error {
	outcome := signal.RunSucceeded
	if report.Action == protocol.RunFailure {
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
			return reportFailure(ctx, tx, state, now, report.FailureMessage)
		}
		if err := recordScheduleBreach(ctx, tx, state, now); err != nil {
			return err
		}
		return failSignal(ctx, tx, state, now, failureTransition{
			at:      now,
			reason:  report.FailureReason(),
			message: report.FailureMessage,
		})
	}
	if run.StartedAt == nil {
		return reportSuccess(ctx, tx, state, now, report.ExecutionSummary)
	}
	return completeMeasuredRun(ctx, tx, state, run, now, report.ExecutionSummary)
}

// insertRunCompletionSQL inserts a terminal execution without a preceding start.
const insertRunCompletionSQL = `
INSERT INTO signal_runs (signal_id, run_id, finished_at, exit_code, outcome, failure_message, execution_summary)
VALUES ($1, nullif($2, '')::uuid, $3, $4, $5, $6, $7)
`

// persistCompletion records execution-specific outcomes; plain activity needs no run row.
func persistCompletion(ctx context.Context, tx pgx.Tx, id string, rowID int64, report protocol.RunReport, outcome signal.RunOutcome, now time.Time) error {
	if rowID == 0 && report.ID == "" && report.ExitCode == nil {
		return nil
	}
	if rowID == 0 {
		tag, err := tx.Exec(ctx, insertRunCompletionSQL, id, report.ID, now, report.ExitCode, outcome, report.FailureMessage, report.ExecutionSummary)
		if err != nil {
			return err
		}
		return checkPingRows("insert run completion", tag.RowsAffected(), 1)
	}

	tag, err := tx.Exec(ctx, `
UPDATE signal_runs
SET finished_at = $2,
    exit_code = $3,
    outcome = $4,
    failure_message = $5,
    execution_summary = $6
WHERE id = $1
`, rowID, now, report.ExitCode, outcome, report.FailureMessage, report.ExecutionSummary)
	if err != nil {
		return err
	}
	return checkPingRows("update run completion", tag.RowsAffected(), 1)
}

// restoresHealth checks whether a completed run can resolve the current outage.
func (state *reportState) restoresHealth(started, now time.Time) bool {
	return state.alerting &&
		state.schedule.StatusDue(state.due, now) != signal.Missing &&
		canRestoreRun(started, state.missingSince, state.lastFailure)
}

// completeStartedRun preserves the start-based schedule and only restores a sufficiently recent execution.
func completeStartedRun(ctx context.Context, tx pgx.Tx, state *reportState, started, now time.Time, summary string) error {
	if err := recordScheduleBreach(ctx, tx, state, now); err != nil {
		return err
	}

	event := signal.Event{
		SignalID:         state.id,
		Kind:             signal.EventPing,
		Reason:           "Successful execution",
		At:               now,
		ExecutionSummary: summary,
	}

	// The start already advanced the schedule. Completion only updates activity and recovery.
	query := `
UPDATE signal_state
SET last_ping = $2
WHERE id = $1
`
	if state.restoresHealth(started, now) {
		event.Kind = signal.EventRestored
		event.OutageStart = state.missingSince
		query = `
UPDATE signal_state
SET last_ping = $2,
    alerting = false,
    missing_since = NULL,
    last_failure_at = NULL,
    failure_reason = ''
WHERE id = $1
`
	}

	tag, err := tx.Exec(ctx, query, state.id, now)
	if err != nil {
		return err
	}
	if err := checkPingRows("update completed signal", tag.RowsAffected(), 1); err != nil {
		return err
	}

	return recordEvent(ctx, tx, event)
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
UPDATE signal_state
SET alerting = true, missing_since = $2, last_failure_at = $2, failure_reason = $3
WHERE id = $1
`, state.id, at, scheduleBreachReason); err != nil {
		return err
	}
	state.alerting, state.missingSince, state.lastFailure = true, &at, &at
	return recordEvent(ctx, tx, signal.Event{
		SignalID: state.id,
		Kind:     signal.EventMissing,
		Reason:   scheduleBreachReason,
		At:       at,
	})
}

// expireRuns marks every overdue execution terminal and records the outage using the earliest breach.
func expireRuns(ctx context.Context, tx pgx.Tx, state *reportState, now time.Time) error {
	if state.pauseMode != "" {
		return nil
	}
	if err := warnSlowRuns(ctx, tx, state, now); err != nil {
		return err
	}
	return expireActiveRuns(ctx, tx, state, now)
}

// expireActiveRuns processes overdue runtimes only when monitoring is enabled.
func expireActiveRuns(ctx context.Context, tx pgx.Tx, state *reportState, now time.Time) error {
	var first, latest *time.Time
	var reason string
	err := tx.QueryRow(ctx, `
WITH expired AS (
    UPDATE signal_runs r SET finished_at = `+runFailureDeadline+`,
        outcome = CASE WHEN r.deadline = `+runFailureDeadline+` THEN 'timed_out' ELSE 'stalled' END,
        timeout_reason = `+runTimeoutReason+`
    WHERE r.signal_id = $1 AND r.outcome = 'running' AND `+runFailureDeadline+` <= $2
    RETURNING id, finished_at, timeout_reason
)
SELECT min(finished_at), max(finished_at), coalesce((array_agg(timeout_reason ORDER BY finished_at, id))[1], '') FROM expired
`, state.id, now).Scan(&first, &latest, &reason)
	if err != nil || first == nil {
		return err
	}
	if state.due != nil && !state.due.Add(state.schedule.GracePeriod).After(*first) {
		if err := recordScheduleBreach(ctx, tx, state, now); err != nil {
			return err
		}
	}
	if err := failSignal(ctx, tx, state, now, failureTransition{
		at:     *first,
		reason: reason,
	}); err != nil {
		return err
	}
	if !state.alerting {
		state.alerting, state.missingSince = true, first
	}
	// A batch can contain multiple expired executions; recovery must follow the latest breach.
	if state.lastFailure == nil || latest.After(*state.lastFailure) {
		state.lastFailure = latest
	}
	_, err = tx.Exec(ctx, `
UPDATE signal_state
SET last_failure_at = greatest(last_failure_at, $2)
WHERE id = $1
`, state.id, latest)
	return err
}
