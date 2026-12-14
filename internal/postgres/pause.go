package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

// PauseSignal serializes monitoring suspension with reports, deadlines and organization mutations.
func (s *Store) PauseSignal(ctx context.Context, id string, request signal.PauseRequest) error {
	if err := request.Validate(); err != nil {
		return err
	}
	return s.changePause(ctx, id, func(tx pgx.Tx, state *reportState, now time.Time) error {
		if state.pauseMode != "" {
			return signal.ErrInvalid
		}
		// Account for an already missed deadline before suspending monitoring.
		if err := processDeadlines(ctx, tx, state, now); err != nil {
			return err
		}
		return pauseSignal(ctx, tx, state, request, now)
	})
}

// ResumeSignal restarts monitoring without recording a synthetic successful ping.
func (s *Store) ResumeSignal(ctx context.Context, id string) error {
	return s.changePause(ctx, id, func(tx pgx.Tx, state *reportState, now time.Time) error {
		if state.pauseMode == "" {
			return nil
		}
		return resumeSignal(ctx, tx, state, now)
	})
}

// changePause restricts controls to authorized browser group members and locks the signal.
func (s *Store) changePause(
	ctx context.Context,
	id string,
	change func(pgx.Tx, *reportState, time.Time) error,
) error {
	scope := group.FromContext(ctx)
	if !isBrowserGroupHistoryScope(ctx, scope) {
		return group.ErrForbidden
	}
	return s.organizationWrite(ctx, scope.Actor, func(tx pgx.Tx) error {
		if err := requireGroup(ctx, tx, scope.Actor, scope.GroupID, group.Member); err != nil {
			return err
		}
		if err := lockSignal(ctx, tx, scope.GroupID, id); err != nil {
			return err
		}

		state, err := readReportState(ctx, tx, id)
		if err != nil {
			return err
		}

		now := time.Now().Truncate(time.Microsecond)
		if err := resumeExpiredPause(ctx, tx, &state, now); err != nil {
			return err
		}

		return change(tx, &state, now)
	})
}

// pauseSignal closes the active outage, suspends deadlines and cancels unsent notifications.
func pauseSignal(
	ctx context.Context,
	tx pgx.Tx,
	state *reportState,
	request signal.PauseRequest,
	now time.Time,
) error {
	var until *time.Time
	if request.Mode == signal.PauseTimed {
		at := now.Add(request.Duration)
		until = &at
	}
	if _, err := tx.Exec(ctx, `
UPDATE signal_state SET pause_mode = $2, paused_at = $3, pause_until = $4,
    alerting = false, missing_since = NULL, last_failure_at = NULL, failure_reason = ''
WHERE id = $1
`, state.id, request.Mode, now, until); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO signal_pauses (signal_id, started_at)
VALUES ($1, $2)
`, state.id, now); err != nil {
		return err
	}
	// Deleting queue rows invalidates outstanding claims and preserves their terminal history.
	if _, err := tx.Exec(ctx, `
DELETE FROM deliveries d
USING signal_events e
WHERE d.event_id = e.id
  AND e.signal_id = $1
`, state.id); err != nil {
		return err
	}
	return recordEvent(ctx, tx, signal.Event{
		SignalID:    state.id,
		Kind:        signal.EventPaused,
		Reason:      "Monitoring paused",
		At:          now,
		OutageStart: state.missingSince,
	})
}

// resumeExpiredPause handles timed expiry before any new report or deadline check.
func resumeExpiredPause(ctx context.Context, tx pgx.Tx, state *reportState, now time.Time) error {
	if state.pauseUntil == nil || now.Before(*state.pauseUntil) {
		return nil
	}
	return resumeSignal(ctx, tx, state, *state.pauseUntil)
}

// resumeSignal restarts the schedule and excludes suspended time from outstanding execution deadlines.
func resumeSignal(ctx context.Context, tx pgx.Tx, state *reportState, at time.Time) error {
	if err := restartPausedSchedule(ctx, tx, state, at); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
UPDATE signal_runs SET
    deadline = deadline + ($2::timestamptz - greatest(started_at, $3::timestamptz)),
    warning_deadline = warning_deadline + ($2::timestamptz - greatest(started_at, $3::timestamptz)),
    heartbeat_deadline = heartbeat_deadline + ($2::timestamptz - greatest(started_at, $3::timestamptz, last_heartbeat_at)),
    progress_deadline = progress_deadline + ($2::timestamptz - greatest(started_at, $3::timestamptz, last_progress_at))
WHERE signal_id = $1 AND outcome = 'running'
`, state.id, at, state.pausedAt); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
UPDATE signal_pauses
SET ended_at = $2
WHERE signal_id = $1
  AND ended_at IS NULL
`, state.id, at); err != nil {
		return err
	}
	if err := recordEvent(ctx, tx, signal.Event{
		SignalID: state.id,
		Kind:     signal.EventResumed,
		Reason:   "Monitoring resumed",
		At:       at,
	}); err != nil {
		return err
	}
	fresh, err := loadReportState(ctx, tx, state.id, false)
	if err != nil {
		return err
	}
	*state = fresh
	return nil
}

// restartPausedSchedule anchors an armed signal at resumption; waiting signals stay waiting.
func restartPausedSchedule(ctx context.Context, tx pgx.Tx, state *reportState, at time.Time) error {
	next, err := nextCronDue(state.schedule, at)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
UPDATE signal_state SET pause_mode = '', paused_at = NULL, pause_until = NULL,
    schedule_anchor = CASE WHEN armed_at IS NOT NULL OR last_ping IS NOT NULL THEN $2::timestamptz END,
    cron_due = CASE WHEN armed_at IS NOT NULL OR last_ping IS NOT NULL THEN $3::timestamptz END
WHERE id = $1
`, state.id, at, next)
	return err
}

// recordPausedCompletion keeps execution outcomes without changing health or sending notifications.
func recordPausedCompletion(
	ctx context.Context,
	tx pgx.Tx,
	state *reportState,
	report protocol.RunReport,
	now time.Time,
) error {
	if report.Action == protocol.RunFailure {
		if _, err := tx.Exec(ctx, `
UPDATE signal_state
SET armed_at = coalesce(armed_at, $2)
WHERE id = $1
`, state.id, now); err != nil {
			return err
		}
		return recordEvent(ctx, tx, signal.Event{
			SignalID:       state.id,
			Kind:           signal.EventFailure,
			Reason:         report.FailureReason(),
			At:             now,
			FailureMessage: report.FailureMessage,
		})
	}
	if _, err := tx.Exec(ctx, `
UPDATE signal_state
SET last_ping = $2
WHERE id = $1
`, state.id, now); err != nil {
		return err
	}
	return recordEvent(ctx, tx, signal.Event{
		SignalID:         state.id,
		Kind:             signal.EventPing,
		Reason:           "Successful ping while paused",
		At:               now,
		ExecutionSummary: report.ExecutionSummary,
	})
}
