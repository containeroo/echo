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

// deliveryLeaseDuration leaves time to acknowledge a bounded send before another worker may reclaim it.
const deliveryLeaseDuration = 30 * time.Second

// ClaimDelivery prepares one due delivery and commits its lease before any external send.
func (s *Store) ClaimDelivery(ctx context.Context) (*signal.DeliveryClaim, error) {
	var claim *signal.DeliveryClaim
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var sealed []byte
		var err error
		claim, sealed, err = loadDueDelivery(ctx, tx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}

		claim.StartedAt = time.Now()
		s.prepareDelivery(ctx, tx, claim, sealed)
		if err := ctx.Err(); err != nil {
			return err
		}

		// Measure the send budget before acquiring the lease so a slow commit cannot extend it.
		claim.SendDeadline = time.Now().Add(signal.DeliveryAttemptTimeout)
		err = tx.QueryRow(ctx, `
UPDATE deliveries d
SET lease_token = gen_random_uuid(),
    lease_expires_at = clock_timestamp() + make_interval(secs => $3)
FROM signal_events e
WHERE d.event_id = $1 AND d.receiver_id = $2 AND e.id = d.event_id
  AND `+firstForAssignment+`
  AND `+assignmentDeadline+` <= clock_timestamp()
RETURNING d.lease_token::text
`, claim.EventID, claim.Receiver.ID, deliveryLeaseDuration.Seconds()).Scan(&claim.Token)
		// A manual retry may have inserted an older event before the signal lock was acquired.
		if errors.Is(err, pgx.ErrNoRows) {
			claim = nil
			return nil
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return claim, nil
}

// loadDueDelivery locks the queue row and protects its signal and receiver during preparation.
func loadDueDelivery(ctx context.Context, tx pgx.Tx) (*signal.DeliveryClaim, []byte, error) {
	var claim signal.DeliveryClaim
	var sealed []byte
	err := tx.QueryRow(ctx, `
SELECT
    d.event_id,
    d.lease_token IS NOT NULL,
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
JOIN receivers r ON r.id = d.receiver_id
JOIN signal_events e ON e.id = d.event_id
JOIN signals m ON m.id = e.signal_id
JOIN groups g ON g.id = m.group_id
WHERE `+assignmentDeadline+` <= now()
  AND `+firstForAssignment+`
ORDER BY d.event_id
LIMIT 1
FOR UPDATE OF d SKIP LOCKED
FOR SHARE OF r, m SKIP LOCKED
`).Scan(
		&claim.EventID,
		&claim.Recovered,
		&claim.Receiver.ID,
		&claim.Receiver.Kind,
		&sealed,
		&claim.Receiver.GroupID,
		&claim.Event.SignalID,
		&claim.Event.Kind,
		&claim.Event.At,
		&claim.Event.Title,
		&claim.Event.Description,
		&claim.Event.Labels,
		(*int64)(&claim.Event.LateAfter),
		(*int64)(&claim.Event.GracePeriod),
		&claim.Event.Cron,
		&claim.Event.Timezone,
		&claim.Event.GroupName,
		&claim.Event.GroupID,
		&claim.Event.Reason,
		&claim.Event.FailureMessage,
		&claim.Event.ExecutionSummary,
		&claim.Event.OutageStart,
		&claim.Event.NextExpected,
		&claim.Event.LastPing,
	)
	if err != nil {
		return nil, nil, err
	}

	claim.Event.DeliveryID = strconv.FormatInt(claim.EventID, 10) + "-" + claim.Receiver.ID
	if claim.Event.LastPing != nil {
		claim.Event.Since = max(0, claim.Event.At.Sub(*claim.Event.LastPing))
	}
	if claim.Event.OutageStart != nil {
		claim.Event.Downtime = max(0, claim.Event.At.Sub(*claim.Event.OutageStart))
	}

	return &claim, sealed, nil
}

// prepareDelivery decrypts and resolves receiver settings while their scope is protected by the claim transaction.
func (s *Store) prepareDelivery(ctx context.Context, tx pgx.Tx, claim *signal.DeliveryClaim, sealed []byte) {
	if err := s.openReceiver(&claim.Receiver, sealed); err != nil {
		claim.PreparationError = err
		return
	}

	resolved, usedSecrets, err := s.resolveReceiverSecrets(ctx, tx, claim.Receiver)
	claim.PreparationError = err
	claim.UsedSecrets = usedSecrets
	if err == nil {
		claim.Receiver = resolved
	}
}

// firstForAssignment prevents a later event from overtaking an unfinished event for the same signal and receiver.
const firstForAssignment = `
NOT EXISTS (
    SELECT 1
    FROM deliveries older
    JOIN signal_events previous ON previous.id = older.event_id
    WHERE older.receiver_id = d.receiver_id
      AND previous.signal_id = e.signal_id
      AND older.event_id < d.event_id
)
`

// assignmentDeadline includes active leases for the pair, even when an older event was manually requeued.
const assignmentDeadline = `greatest(d.next_attempt, (
    SELECT max(active.lease_expires_at)
    FROM deliveries active
    JOIN signal_events leased ON leased.id = active.event_id
    WHERE active.receiver_id = d.receiver_id AND leased.signal_id = e.signal_id
))`

// NextDeliveryDeadline includes lease expiration so abandoned work becomes eligible without polling.
func (s *Store) NextDeliveryDeadline(ctx context.Context) (time.Time, error) {
	return s.nextDeadline(ctx, `
SELECT min(`+assignmentDeadline+`)
FROM deliveries d
JOIN signal_events e ON e.id = d.event_id
WHERE
`+firstForAssignment)
}

// deliveryCompletion contains the persisted counters protected by the queue row lock.
type deliveryCompletion struct {
	// historyID identifies the retained delivery history.
	historyID int64
	// attemptCount counts completed lifetime attempts.
	attemptCount int
	// budgetUsed counts completed attempts in the current retry budget.
	budgetUsed int
}

// CompleteDelivery acknowledges only a current lease; cancellation or reclamation makes stale results harmless.
func (s *Store) CompleteDelivery(ctx context.Context, claim *signal.DeliveryClaim, failure error) (signal.DeliveryResult, error) {
	if claim.PreparationError == nil && mustRedactDeliveryError(failure, claim.UsedSecrets) {
		failure = errors.New("receiver delivery failed")
	}
	var result signal.DeliveryResult
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		completion, err := lockDeliveryCompletion(ctx, tx, claim)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}

		result = signal.DeliveryResult{
			Attempted:  true,
			Failure:    failure,
			Diagnostic: deliveryDiagnostic(failure),
			DeliveryID: claim.Event.DeliveryID,
			ReceiverID: claim.Receiver.ID,
			SignalID:   claim.Event.SignalID,
			Attempt:    completion.attemptCount + 1,
		}
		result.Status, err = s.finishDelivery(ctx, tx, claim, completion, failure, result.Diagnostic)
		return err
	})
	if err != nil {
		return signal.DeliveryResult{}, err
	}
	return result, nil
}

// lockDeliveryCompletion fences expired, cancelled and replaced leases before modifying history.
func lockDeliveryCompletion(ctx context.Context, tx pgx.Tx, claim *signal.DeliveryClaim) (deliveryCompletion, error) {
	var completion deliveryCompletion
	err := tx.QueryRow(ctx, `
SELECT h.id, h.attempts, h.budget_used
FROM deliveries d
JOIN notification_deliveries h ON h.event_id = d.event_id AND h.receiver_id = d.receiver_id
WHERE d.event_id = $1 AND d.receiver_id = $2
  AND d.lease_token = $3::text::uuid AND d.lease_expires_at > clock_timestamp()
FOR UPDATE OF d
`, claim.EventID, claim.Receiver.ID, claim.Token).Scan(
		&completion.historyID,
		&completion.attemptCount,
		&completion.budgetUsed,
	)
	return completion, err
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
func deliveryOutcome(
	policy signal.RetryPolicy,
	used int,
	now time.Time,
	failure error,
) (status signal.DeliveryStatus, nextAttempt, finishedAt *time.Time) {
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
func (s *Store) finishDelivery(
	ctx context.Context,
	tx pgx.Tx,
	claim *signal.DeliveryClaim,
	completion deliveryCompletion,
	failure error,
	diagnostic string,
) (signal.DeliveryStatus, error) {
	number := completion.attemptCount + 1
	used := completion.budgetUsed + 1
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
		completion.historyID,
		number,
		now,
		max(0, now.Sub(claim.StartedAt).Milliseconds()),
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
		completion.historyID,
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
SET next_attempt = $3, lease_token = NULL, lease_expires_at = NULL
WHERE event_id = $1 AND receiver_id = $2
`, claim.EventID, claim.Receiver.ID, next)
		return outcome, err
	}
	_, err = tx.Exec(ctx, `
DELETE FROM deliveries
WHERE event_id = $1 AND receiver_id = $2
`, claim.EventID, claim.Receiver.ID)
	return outcome, err
}

// mustRedactDeliveryError reports when an outgoing error could expose resolved credentials.
func mustRedactDeliveryError(err error, usedSecrets bool) bool {
	return err != nil && usedSecrets && !isHTTPDeliveryError(err)
}
