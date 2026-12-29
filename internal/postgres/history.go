package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
)

const (
	// historyAttemptPreviewLimit bounds the attempt list embedded in one history entry.
	historyAttemptPreviewLimit = 20
	// availabilityWindow limits the signal overview to thirty days of covered monitoring.
	availabilityWindow = 30 * 24 * time.Hour
	// availabilityBucketCount is the number of rolling daily history buckets.
	availabilityBucketCount = 30
)

// History reads a combined signal and notification timeline under current group permissions.
func (s *Store) History(ctx context.Context, q signal.HistoryQuery) (signal.HistoryPage, error) {
	if err := q.Validate(); err != nil {
		return signal.HistoryPage{}, err
	}

	scope := group.FromContext(ctx)
	if err := authorizeHistoryRead(ctx, s.db, scope); err != nil {
		return signal.HistoryPage{}, err
	}

	_, where, args, err := signalReadScope(ctx, scope)
	if err != nil {
		return signal.HistoryPage{}, err
	}

	// Use (timestamp, source, ID) as a total ordering: IDs from the two event tables can overlap.
	query := historyTimelineSQLPrefix + where + historyTimelineSQLSuffix
	rows, err := s.db.Query(ctx, query, historyArgs(args, q)...)
	if err != nil {
		return signal.HistoryPage{}, err
	}

	entries, err := pgx.CollectRows(rows, scanHistoryEntry)
	if err != nil {
		return signal.HistoryPage{}, err
	}

	result := signal.HistoryPage{Entries: entries}
	// Use the extra fetched entry to determine whether another page exists.
	if len(entries) > signal.HistoryPageSize {
		result.Entries = entries[:signal.HistoryPageSize]
		result.Next = result.Entries[len(result.Entries)-1].Encode()
	}

	return result, nil
}

// historyArgs appends the timeline parameters after the two scope parameters.
func historyArgs(scope []any, q signal.HistoryQuery) []any {
	var before *time.Time // nil disables the exclusive cursor predicate on the first page
	if !q.Before.At.IsZero() {
		before = &q.Before.At
	}

	var start, end *time.Time
	if q.Window != nil {
		start, end = &q.Window.From, &q.Window.Until
	}

	return append(scope,
		// $3–$5: signal and text filters.
		q.SignalID == "", signalIDParameter(q.SignalID), q.Search,
		// $6–$8: exclusive cursor across both event sources.
		before, q.Before.Source, q.Before.ID,
		// $9–$11: event selection, page lookahead and delivery previews.
		q.Kind, signal.HistoryPageSize+1, historyAttemptPreviewLimit,
		// $12–$14: optional time window and receiver filter.
		start, end, q.ReceiverID,
	)
}

// authorizeHistoryRead permits browser history across accessible groups or within one authorized group.
func authorizeHistoryRead(ctx context.Context, db organizationQuery, scope group.Scope) error {
	if scope.Global || apitoken.FromContext(ctx).TokenID != "" {
		return group.ErrForbidden
	}
	if scope.GroupID == "" {
		// The all-groups query applies the actor's current access to each row.
		return nil
	}
	return requireGroup(ctx, db, scope.Actor, scope.GroupID, group.Viewer)
}

// Availability computes observed time outside persisted outages within retained coverage.
func (s *Store) Availability(ctx context.Context, id string) (signal.Availability, error) {
	scope := group.FromContext(ctx)
	if !isBrowserGroupHistoryScope(ctx, scope) {
		return signal.Availability{}, group.ErrForbidden
	}

	if err := requireGroup(ctx, s.db, scope.Actor, scope.GroupID, group.Viewer); err != nil {
		return signal.Availability{}, err
	}

	_, where, args, err := signalReadScope(ctx, scope)
	if err != nil {
		return signal.Availability{}, err
	}

	// Clip outages and daily buckets to the measured window; unobserved time must not count as uptime.
	query := availabilitySQLPrefix + where + availabilitySQLSuffix
	var result signal.Availability
	err = s.db.QueryRow(ctx, query, append(args,
		signalIDParameter(id),
		min(availabilityWindow, s.maintenancePolicy.HistoryRetention).Microseconds(),
		availabilityBucketCount,
	)...).Scan(
		&result.From,
		&result.Until,
		&result.Percent,
		&result.Incidents,
		&result.Days,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return signal.Availability{}, signal.ErrUnknown
	}

	return result, err
}

// RetryDelivery admits an exhausted delivery only if its receiver remains assigned and in scope.
func (s *Store) RetryDelivery(ctx context.Context, id int64) error {
	scope := group.FromContext(ctx)
	if !isBrowserGroupHistoryScope(ctx, scope) {
		return group.ErrForbidden
	}

	return s.organizationWrite(ctx, scope.Actor, func(tx pgx.Tx) error {
		return retryDelivery(ctx, tx, scope, id)
	})
}

// retryDelivery authorizes and requeues an exhausted delivery in the organization transaction.
func retryDelivery(ctx context.Context, tx pgx.Tx, scope group.Scope, id int64) error {
	if err := requireGroup(ctx, tx, scope.Actor, scope.GroupID, group.Manager); err != nil {
		return err
	}

	target, err := loadExhaustedDelivery(ctx, tx, scope.GroupID, id)
	if err != nil {
		return err
	}

	// Lock the signal before its assigned receiver to preserve the existing mutation lock order.
	if err := lockSignal(ctx, tx, scope.GroupID, target.signalID); err != nil {
		return err
	}

	if err := lockAssignedReceiver(ctx, tx, scope.GroupID, target); err != nil {
		return err
	}

	if err := resetDeliveryBudget(ctx, tx, id); err != nil {
		return err
	}

	return enqueueRetriedDelivery(ctx, tx, target)
}

// deliveryRetryTarget identifies the original event and receiver of an exhausted delivery.
type deliveryRetryTarget struct {
	// signalID identifies the signal whose group governs authorization.
	signalID string
	// receiverID identifies the original receiver.
	receiverID string
	// eventID identifies the original notification event.
	eventID int64
}

// loadExhaustedDelivery selects an exhausted delivery within the requested group.
func loadExhaustedDelivery(ctx context.Context, tx pgx.Tx, groupID string, id int64) (deliveryRetryTarget, error) {
	var target deliveryRetryTarget
	err := tx.QueryRow(ctx, `
SELECT e.signal_id, h.receiver_id, h.event_id
FROM notification_deliveries h
JOIN signal_events e ON e.id = h.event_id
JOIN signals m ON m.id = e.signal_id
WHERE h.id = $1
    AND m.group_id = $2
    AND h.status = 'exhausted'
`, id, groupID).Scan(
		&target.signalID,
		&target.receiverID,
		&target.eventID,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return deliveryRetryTarget{}, signal.ErrRetryUnavailable
	}
	return target, err
}

// lockAssignedReceiver locks the original receiver only if its assignment is still enabled and in scope.
func lockAssignedReceiver(ctx context.Context, tx pgx.Tx, groupID string, target deliveryRetryTarget) error {
	var receiver string
	err := tx.QueryRow(ctx, `
SELECT r.id
FROM receivers r
JOIN signal_receivers sr ON sr.receiver_id = r.id
JOIN signal_state m ON m.id = sr.signal_id AND m.pause_mode = ''
WHERE r.id = $1
    AND sr.signal_id = $2 AND sr.enabled
    AND (r.group_id IS NULL OR r.group_id = $3)
FOR SHARE OF r
`, target.receiverID, target.signalID, groupID).Scan(&receiver)
	if errors.Is(err, pgx.ErrNoRows) {
		return signal.ErrRetryUnavailable
	}
	return err
}

// resetDeliveryBudget resets retry counters while preserving the delivery identity and lifetime attempts.
func resetDeliveryBudget(ctx context.Context, tx pgx.Tx, id int64) error {
	tag, err := tx.Exec(ctx, `
UPDATE notification_deliveries
SET status = 'pending',
    budget_used = 0,
    finished_at = NULL,
    updated_at = clock_timestamp(),
    last_error = ''
WHERE id = $1 AND status = 'exhausted'
`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return signal.ErrRetryUnavailable
	}
	return nil
}

// enqueueRetriedDelivery restores pending work for the original event and receiver.
func enqueueRetriedDelivery(ctx context.Context, tx pgx.Tx, target deliveryRetryTarget) error {
	_, err := tx.Exec(ctx, `
INSERT INTO deliveries (event_id, receiver_id)
VALUES ($1, $2)
`, target.eventID, target.receiverID)
	return err
}

// isBrowserGroupHistoryScope restricts browser-only history operations to a concrete group and human principal.
func isBrowserGroupHistoryScope(ctx context.Context, scope group.Scope) bool {
	return !scope.Global && scope.GroupID != "" && apitoken.FromContext(ctx).TokenID == ""
}

// historyTimelineSQLPrefix selects the input rows before applying the authorized scope.
const historyTimelineSQLPrefix = `
WITH visible AS (
    SELECT
        m.id,
        m.slug,
        m.group_id,
        m.title,
        st.pause_mode,
        g.name AS group_name,
        (u.is_admin OR coalesce(gm.role = 'manager', false)) AS can_manage
    FROM signals m
    JOIN signal_state st ON st.id = m.id
    JOIN groups g ON g.id = m.group_id
`

// historyTimelineSQLSuffix computes the scoped timeline page.
const historyTimelineSQLSuffix = `
    AND ($3::boolean OR m.id = $4::text::uuid)
), timeline AS (
    SELECT
        e.occurred_at AS at,
        0 AS source,
        e.id,
        m.id AS signal_id,
        m.slug AS signal_slug,
        m.group_id,
        m.group_name,
        m.title,
        e.kind,
        e.reason,
        e.failure_message,
        e.execution_summary,
        e.outage_start,
        '' AS receiver,
        '' AS trigger_kind,
        '' AS status,
        NULL::timestamptz AS queued_at,
        NULL::timestamptz AS next_attempt,
        0 AS attempts,
        false AS can_retry,
        false AS show_attempts
    FROM signal_activity e
    JOIN visible m ON m.id = e.signal_id
    WHERE $9 = 'all'
        OR ($9 = 'significant' AND e.kind <> 'ping')
        OR ($9 = 'ping' AND e.kind = 'ping')
        OR ($9 = 'lifecycle' AND e.kind <> 'ping')
    UNION ALL
    SELECT
        h.updated_at,
        1,
        h.id,
        m.id,
        m.slug,
        m.group_id,
        m.group_name,
        m.title,
        'notification',
        CASE
            WHEN h.receiver_group_id IS NULL OR h.receiver_group_id = m.group_id
                THEN h.last_error
            ELSE ''
        END,
        '',
        '',
        NULL::timestamptz,
        CASE
            WHEN h.receiver_group_id IS NULL OR h.receiver_group_id = m.group_id
                THEN h.receiver_name
            ELSE 'Previous group receiver'
        END,
        e.kind,
        h.status,
        h.queued_at,
        d.next_attempt,
        CASE
            WHEN h.receiver_group_id IS NULL OR h.receiver_group_id = m.group_id
                THEN h.attempts
            ELSE 0
        END,
        (
            m.can_manage
            AND m.pause_mode = ''
            AND h.status = 'exhausted'
            AND EXISTS (
                SELECT 1
                FROM receivers r
                JOIN signal_receivers sr ON sr.receiver_id = r.id
                WHERE r.id = h.receiver_id
                    AND sr.signal_id = m.id AND sr.enabled
                    AND (r.group_id IS NULL OR r.group_id = m.group_id)
            )
        ),
        (h.receiver_group_id IS NULL OR h.receiver_group_id = m.group_id)
    FROM notification_deliveries h
    JOIN signal_events e ON e.id = h.event_id
    JOIN visible m ON m.id = e.signal_id
    LEFT JOIN deliveries d ON d.event_id = h.event_id
        AND d.receiver_id = h.receiver_id
    WHERE $9 IN ('all', 'significant', 'notification')
        AND ($14 = '' OR (
            h.receiver_id = $14
            AND (h.receiver_group_id IS NULL OR h.receiver_group_id = m.group_id)
        ))
), page AS (
    SELECT *
    FROM timeline t
    WHERE (
        $5 = ''
        OR strpos(
            lower(concat_ws(' ', title, group_name, kind, reason, failure_message, execution_summary, receiver, trigger_kind, status)),
            lower($5)
        ) > 0
    )
        AND ($12::timestamptz IS NULL OR t.at >= $12)
        AND ($13::timestamptz IS NULL OR t.at < $13)
        AND ($6::timestamptz IS NULL OR (t.at, t.source, t.id) < ($6, $7, $8))
    ORDER BY at DESC, source DESC, id DESC
    LIMIT $10
)
SELECT
    at,
    source,
    id,
    signal_id,
    signal_slug,
    group_id,
    group_name,
    title,
    kind,
    reason,
    failure_message,
    execution_summary,
    outage_start,
    receiver,
    trigger_kind,
    status,
    queued_at,
    next_attempt,
    attempts,
    can_retry,
    CASE
        WHEN show_attempts THEN coalesce((
            SELECT jsonb_agg(
                jsonb_build_object(
                    'number', a.number,
                    'at', a.finished_at,
                    'duration_ms', a.duration_ms,
                    'outcome', a.outcome,
                    'error', a.error,
                    'next_attempt', a.next_attempt
                ) ORDER BY a.number DESC
            )
            FROM (
                SELECT *
                FROM delivery_attempts
                WHERE delivery_id = page.id
                ORDER BY number DESC
                LIMIT $11
            ) a
        ), '[]'::jsonb)
        ELSE '[]'::jsonb
    END
FROM page
ORDER BY at DESC, source DESC, id DESC
`

// availabilitySQLPrefix selects the input rows before applying the authorized scope.
const availabilitySQLPrefix = `
WITH coverage AS (
    SELECT
        m.id,
        now() AS measured_until,
        CASE
            WHEN history_since IS NOT NULL THEN greatest(
                history_since,
                (SELECT history_floor FROM maintenance_status WHERE singleton),
                now() - $4::bigint * interval '1 microsecond'
            )
        END AS since,
        CASE
            WHEN pause_mode <> '' THEN NULL
            WHEN alerting THEN missing_since
            ELSE least(
                CASE WHEN st.schedule_deadline <= now() THEN st.schedule_deadline END,
                (SELECT min(` + runFailureDeadline + `) FROM signal_runs r
                 WHERE r.signal_id = m.id AND r.outcome = 'running' AND ` + runFailureDeadline + ` <= now())
            )
        END AS open_outage
    FROM signals m
    JOIN signal_state st ON st.id = m.id
    JOIN groups g ON g.id = m.group_id
`

// availabilitySQLSuffix computes the scoped availability aggregates.
const availabilitySQLSuffix = `
    AND m.id = $3::text::uuid
), outages AS (
    SELECT
        greatest(e.outage_start, c.since) AS outage_from,
        least(e.occurred_at, c.measured_until) AS outage_until
    FROM coverage c
    JOIN signal_events e ON e.signal_id = c.id
    WHERE e.kind IN ('restored', 'paused')
        AND e.outage_start IS NOT NULL
        AND e.occurred_at > c.since
        AND e.outage_start < c.measured_until
        AND e.occurred_at > e.outage_start
    UNION ALL
    SELECT
        greatest(c.open_outage, c.since),
        c.measured_until
    FROM coverage c
    WHERE c.open_outage IS NOT NULL
        AND c.open_outage < c.measured_until
        AND c.since IS NOT NULL
), segments AS (
    -- Subtract suspended intervals from the retained monitoring range. Active pauses
    -- are clipped to this snapshot, and closed pauses survive history event pruning.
    SELECT unnest(
        tstzmultirange(tstzrange(c.since, c.measured_until, '[)')) - coalesce((
            SELECT range_agg(tstzrange(p.started_at, coalesce(p.ended_at, c.measured_until), '[)'))
            FROM signal_pauses p WHERE p.signal_id = c.id AND p.started_at < c.measured_until
        ), '{}'::tstzmultirange)
    ) AS span
    FROM coverage c WHERE c.since < c.measured_until
), outage_segments AS (
    SELECT s.span * tstzrange(o.outage_from, o.outage_until, '[)') AS span
    FROM segments s JOIN outages o
      ON s.span && tstzrange(o.outage_from, o.outage_until, '[)')
), measured AS (
    SELECT
        (SELECT min(lower(span)) FROM segments) AS since,
        c.measured_until,
        coalesce((SELECT sum(extract(epoch FROM upper(span) - lower(span))) FROM segments), 0) AS covered,
        coalesce((SELECT sum(extract(epoch FROM upper(span) - lower(span))) FROM outage_segments), 0) AS downtime,
        (SELECT count(*) FROM signal_events e
         WHERE e.signal_id = c.id AND e.kind = 'missing'
           AND e.occurred_at >= c.since AND e.occurred_at <= c.measured_until) AS incidents
    FROM coverage c
), buckets AS (
    SELECT
        c.measured_until - n * interval '24 hours' AS bucket_until,
        c.measured_until - (n + 1) * interval '24 hours' AS bucket_from
    FROM coverage c CROSS JOIN generate_series(0, $5::integer - 1) AS n
), bucket_ranges AS (
    SELECT b.*, tstzrange(bucket_from, bucket_until, '[)') AS span FROM buckets b
), bucket_coverage AS (
    SELECT b.*,
        coalesce((SELECT max(extract(epoch FROM upper(o.span * b.span) - lower(o.span * b.span)))
                  FROM outage_segments o WHERE o.span && b.span), 0) AS longest,
        coalesce((SELECT sum(extract(epoch FROM least(p.ended_at, b.bucket_until) - greatest(p.started_at, b.bucket_from)))
                  FROM signal_pauses p JOIN coverage c ON c.id = p.signal_id
                  WHERE p.started_at < b.bucket_until AND (p.ended_at IS NULL OR p.ended_at > b.bucket_from)), 0) AS paused,
        (SELECT min(lower(s.span * b.span)) FROM segments s WHERE s.span && b.span) AS measured_from,
        coalesce((SELECT sum(extract(epoch FROM upper(s.span * b.span) - lower(s.span * b.span)))
                  FROM segments s WHERE s.span && b.span), 0) AS covered,
        coalesce((SELECT sum(extract(epoch FROM upper(o.span * b.span) - lower(o.span * b.span)))
                  FROM outage_segments o WHERE o.span && b.span), 0) AS downtime
    FROM bucket_ranges b
), daily AS (
    SELECT bucket_from, bucket_until, measured_from, covered, downtime, longest, paused,
        CASE WHEN covered > 0 THEN greatest(0, least(100, 100 * (covered - downtime) / covered))::float8 END AS percent
    FROM bucket_coverage
)
SELECT
    since,
    measured_until,
    CASE
        WHEN covered > 0 THEN greatest(0, least(100, 100 * (covered - downtime) / covered))::float8
        ELSE 0
    END,
    incidents,
    (
        SELECT coalesce(
            jsonb_agg(
                jsonb_build_object(
                    'from', bucket_from,
                    'until', bucket_until,
                    'measured_from', measured_from,
                    'covered_seconds', covered,
                    'down_seconds', downtime,
                    'longest_seconds', longest,
                    'paused_seconds', paused,
                    'percent', percent
                ) ORDER BY bucket_from
            ),
            '[]'::jsonb
        )
        FROM daily
    )
FROM measured
`

// scanHistoryEntry maps the timeline projection to a history entry.
func scanHistoryEntry(row pgx.CollectableRow) (signal.HistoryEntry, error) {
	var e signal.HistoryEntry
	err := row.Scan(
		&e.At,
		&e.Source,
		&e.ID,
		&e.SignalID,
		&e.SignalSlug,
		&e.GroupID,
		&e.GroupName,
		&e.Title,
		&e.Kind,
		&e.Reason,
		&e.FailureMessage,
		&e.ExecutionSummary,
		&e.OutageStart,
		&e.Receiver,
		&e.Trigger,
		&e.Status,
		&e.QueuedAt,
		&e.NextAttempt,
		&e.AttemptCount,
		&e.CanRetry,
		&e.Attempts,
	)
	return e, err
}
