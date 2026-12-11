package postgres

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
)

// leasedDelivery holds the locked queue row and the immutable data for one attempt.
type leasedDelivery struct {
	// eventID identifies the queued event.
	eventID int64
	// historyID identifies the retained delivery history.
	historyID int64
	// attemptCount counts completed lifetime attempts.
	attemptCount int
	// budgetUsed counts completed attempts in the current retry budget.
	budgetUsed int
	// receiver contains the destination identity and kind.
	receiver signal.Receiver
	// sealed contains the encrypted receiver settings.
	sealed []byte
	// event contains the event and its notification context.
	event signal.Event
}

// DeliverNext leases and processes one due notification, separating committed failures from storage errors.
func (s *Store) DeliverNext(ctx context.Context, send func(context.Context, signal.Receiver, signal.Event) error) (signal.DeliveryResult, error) {
	var result signal.DeliveryResult
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		leased, err := leaseDueDelivery(ctx, tx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}

		started := time.Now()
		result.Attempted = true
		result.Failure = s.deliverReceiver(ctx, tx, leased.receiver, leased.sealed, leased.event, send)
		result.Diagnostic = deliveryDiagnostic(result.Failure)
		result.DeliveryID = leased.event.DeliveryID
		result.ReceiverID = leased.receiver.ID
		result.SignalID = leased.event.SignalID
		result.Attempt = leased.attemptCount + 1

		// Persist failed sends too, so retry admission and history commit together.
		result.Status, err = s.finishDelivery(ctx, tx, leased, started, result.Failure, result.Diagnostic)
		return err
	})
	if err != nil {
		return signal.DeliveryResult{}, err
	}

	return result, nil
}

// leaseDueDelivery locks one eligible queue row and its receiver until the attempt transaction ends.
func leaseDueDelivery(ctx context.Context, tx pgx.Tx) (leasedDelivery, error) {
	var leased leasedDelivery
	err := tx.QueryRow(ctx, `
SELECT
    d.event_id,
    h.id,
    h.attempts,
    h.budget_used,
    r.id,
    r.kind,
    r.encrypted_settings,
    coalesce(r.group_id, ''),
    e.signal_id,
    e.kind,
    e.occurred_at,
    m.title,
    m.description,
    m.labels,
    coalesce(e.schedule_every_ns, m.expected_every_ns),
    coalesce(e.schedule_grace_ns, m.grace_period_ns),
    coalesce(e.schedule_cron, m.cron),
    coalesce(e.schedule_timezone, m.timezone),
    g.name,
    m.group_id,
    e.reason,
    e.failure_message,
    e.execution_summary,
    e.outage_start,
    e.next_expected_at,
    CASE
        WHEN e.schedule_every_ns IS NOT NULL THEN e.last_ping_at
        ELSE (
            SELECT max(p.occurred_at)
            FROM signal_events p
            WHERE p.signal_id = e.signal_id
                AND p.kind IN ('ping', 'restored')
                AND p.occurred_at <= e.occurred_at
        )
    END
FROM deliveries d
JOIN notification_deliveries h ON h.event_id = d.event_id AND h.receiver_id = d.receiver_id
JOIN receivers r ON r.id = d.receiver_id
JOIN signal_events e ON e.id = d.event_id
JOIN signals m ON m.id = e.signal_id
JOIN groups g ON g.id = m.group_id
WHERE d.next_attempt <= now()
  AND
`+firstForReceiver+`
ORDER BY d.event_id
LIMIT 1
FOR UPDATE OF d SKIP LOCKED
FOR SHARE OF r SKIP LOCKED
`).Scan(
		&leased.eventID,
		&leased.historyID,
		&leased.attemptCount,
		&leased.budgetUsed,
		&leased.receiver.ID,
		&leased.receiver.Kind,
		&leased.sealed,
		&leased.receiver.GroupID,
		&leased.event.SignalID,
		&leased.event.Kind,
		&leased.event.At,
		&leased.event.Title,
		&leased.event.Description,
		&leased.event.Labels,
		(*int64)(&leased.event.LateAfter),
		(*int64)(&leased.event.GracePeriod),
		&leased.event.Cron,
		&leased.event.Timezone,
		&leased.event.GroupName,
		&leased.event.GroupID,
		&leased.event.Reason,
		&leased.event.FailureMessage,
		&leased.event.ExecutionSummary,
		&leased.event.OutageStart,
		&leased.event.NextExpected,
		&leased.event.LastPing,
	)
	if err != nil {
		return leasedDelivery{}, err
	}

	leased.event.DeliveryID = strconv.FormatInt(leased.eventID, 10) + "-" + leased.receiver.ID
	if leased.event.LastPing != nil {
		leased.event.Since = max(0, leased.event.At.Sub(*leased.event.LastPing))
	}
	if leased.event.OutageStart != nil {
		leased.event.Downtime = max(0, leased.event.At.Sub(*leased.event.OutageStart))
	}

	return leased, nil
}

// deliverReceiver opens the receiver, resolves credentials and sends with safe error handling.
func (s *Store) deliverReceiver(
	ctx context.Context,
	tx pgx.Tx,
	r signal.Receiver,
	sealed []byte,
	e signal.Event,
	send func(context.Context, signal.Receiver, signal.Event) error,
) error {
	if err := s.openReceiver(&r, sealed); err != nil {
		return err
	}

	r, usedSecrets, err := s.resolveReceiverSecrets(ctx, tx, r)
	if err != nil {
		return err
	}

	err = send(ctx, r, e)
	if mustRedactDeliveryError(err, usedSecrets) {
		return errors.New("receiver delivery failed")
	}
	return err
}

// firstForReceiver serializes deliveries in event order for each receiver.
const firstForReceiver = `
NOT EXISTS (
    SELECT 1
    FROM deliveries older
    WHERE older.receiver_id = d.receiver_id
      AND older.event_id < d.event_id
)
`

// NextDeliveryDeadline considers only the first pending event for each receiver.
func (s *Store) NextDeliveryDeadline(ctx context.Context) (time.Time, error) {
	return s.nextDeadline(ctx, `
SELECT min(next_attempt)
FROM deliveries d
WHERE
`+firstForReceiver)
}

// isHTTPDeliveryError recognizes errors that contain only the HTTP status code.
func isHTTPDeliveryError(err error) bool {
	response, ok := errors.AsType[*signal.HTTPDeliveryError](err)
	return ok && response != nil
}

// deliveryDiagnostic returns a safe, bounded diagnostic and never persists arbitrary provider text.
func deliveryDiagnostic(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, secret.ErrUnavailable) {
		return "Receiver credential unavailable"
	}
	if response, ok := errors.AsType[*signal.HTTPDeliveryError](err); ok && response != nil && signal.ValidHTTPStatusCode(response.StatusCode) {
		return response.Error()
	}
	return "Receiver delivery failed"
}

// deliveryOutcome determines the terminal status or next retry deadline for a completed attempt.
func deliveryOutcome(policy signal.RetryPolicy, used int, now time.Time, failure error) (status signal.DeliveryStatus, nextAttempt, finishedAt *time.Time) {
	if failure == nil {
		return signal.DeliveryDelivered, nil, &now
	}
	if used >= policy.MaxAttempts {
		return signal.DeliveryExhausted, nil, &now
	}

	due := now.Add(policy.Delay(used))
	return signal.DeliveryRetrying, &due, nil
}

// finishDelivery records the completed attempt and updates the queue atomically.
func (s *Store) finishDelivery(ctx context.Context, tx pgx.Tx, leased leasedDelivery, started time.Time, failure error, diagnostic string) (signal.DeliveryStatus, error) {
	number := leased.attemptCount + 1
	used := leased.budgetUsed + 1
	now := time.Now()
	outcome, next, finished := deliveryOutcome(s.retryPolicy, used, now, failure)
	_, err := tx.Exec(ctx, `
INSERT INTO delivery_attempts (
    delivery_id,
    number,
    finished_at,
    duration_ms,
    outcome,
    error,
    next_attempt
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
`,
		leased.historyID,
		number,
		now,
		now.Sub(started).Milliseconds(),
		outcome,
		diagnostic,
		next,
	)
	if err != nil {
		return outcome, err
	}
	_, err = tx.Exec(ctx, `
UPDATE notification_deliveries
SET status = $2,
    updated_at = $3,
    finished_at = $4,
    attempts = $5,
    budget_used = $6,
    last_error = $7
WHERE id = $1
`,
		leased.historyID,
		outcome,
		now,
		finished,
		number,
		used,
		diagnostic,
	)
	if err != nil {
		return outcome, err
	}
	if next != nil {
		_, err = tx.Exec(ctx, `
UPDATE deliveries
SET next_attempt = $3
WHERE event_id = $1 AND receiver_id = $2
`, leased.eventID, leased.receiver.ID, next)
		return outcome, err
	}
	_, err = tx.Exec(ctx, `
DELETE FROM deliveries
WHERE event_id = $1 AND receiver_id = $2
`, leased.eventID, leased.receiver.ID)
	return outcome, err
}

// mustRedactDeliveryError reports when an outgoing error could expose resolved credentials.
func mustRedactDeliveryError(err error, usedSecrets bool) bool {
	return err != nil && usedSecrets && !isHTTPDeliveryError(err)
}
