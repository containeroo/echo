package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// historyEventLimit bounds the recent event history returned per query.
const historyEventLimit = 100

// SaveSignal persists a signal and returns its immutable identifier.
func (s *Store) SaveSignal(ctx context.Context, m signal.SaveRequest) (string, error) {
	if err := m.ValidateMonitoring(); err != nil {
		return "", err
	}
	if err := signal.ValidateReceiverAssignments(m); err != nil {
		return "", err
	}
	var saved string
	scope := group.FromContext(ctx)
	err := s.organizationWrite(ctx, scope.Actor, func(tx pgx.Tx) error {
		var err error
		saved, err = s.saveSignal(ctx, tx, scope, m)
		return err
	})
	if err != nil {
		return "", err
	}
	return saved, nil
}

// saveSignal authorizes an ordinary signal replacement before shared persistence.
func (s *Store) saveSignal(ctx context.Context, tx pgx.Tx, scope group.Scope, m signal.SaveRequest) (string, error) {
	if err := requireGroup(ctx, tx, scope.Actor, scope.GroupID, group.Member); err != nil {
		return "", err
	}
	if m.ID != "" {
		if err := unmanagedSignal(ctx, tx, scope.GroupID, m.ID); err != nil {
			return "", err
		}
	}
	return s.persistSignal(ctx, tx, scope.GroupID, m, signalReplace)
}

// signalSaveMode distinguishes full user replacements from declarative reconciliation.
type signalSaveMode uint8

const (
	// signalReplace applies explicit arming and receiver mute choices from browser or API callers.
	signalReplace signalSaveMode = iota
	// signalReconcile preserves existing operational choices during a YAML reload or adoption.
	signalReconcile
)

// persistSignal writes signal configuration, schedule changes and assignments atomically.
// The caller must hold the organization lock and authorize the mutation or adoption.
func (s *Store) persistSignal(ctx context.Context, tx pgx.Tx, groupID string, m signal.SaveRequest, mode signalSaveMode) (string, error) {
	if err := validateReceiverScope(ctx, tx, groupID, m.Receivers); err != nil {
		return "", err
	}

	if m.ID == "" {
		if err := checkGroupQuota(ctx, tx, groupID, s.quotas.Signals, signalQuotaSQL); err != nil {
			return "", err
		}
	}

	recalculate := m.ID == ""
	if m.ID != "" {
		changed, err := prepareSignalUpdate(ctx, tx, groupID, &m, mode)
		if err != nil {
			return "", err
		}
		recalculate = changed
	}

	id, baseline, secured, err := writeSignal(ctx, tx, groupID, m)
	if err != nil {
		return "", signalSaveError(err)
	}
	if m.Secure && !secured {
		return "", signal.InvalidField("ping_token", "Generate or enter a token to secure this signal.")
	}

	if recalculate {
		if err := updateCronDue(ctx, tx, id, m.Schedule, baseline); err != nil {
			return "", err
		}
	}
	if err := replaceReceiverAssignments(ctx, tx, id, m); err != nil {
		return "", err
	}
	return id, nil
}

// prepareSignalUpdate locks the scoped signal and decides whether its persisted cron deadline must change.
func prepareSignalUpdate(ctx context.Context, tx pgx.Tx, groupID string, m *signal.SaveRequest, mode signalSaveMode) (bool, error) {
	if err := lockSignal(ctx, tx, groupID, m.ID); err != nil {
		return false, err
	}
	var scheduleChanged, waiting bool
	err := tx.QueryRow(ctx, `
SELECT (expected_every_ns, grace_period_ns, cron, timezone) IS DISTINCT FROM ($3::bigint, $4::bigint, $5::text, $6::text),
       coalesce(schedule_anchor, last_ping, armed_at) IS NULL
FROM signals JOIN signal_state USING (id)
WHERE id = $1 AND group_id = $2
`, m.ID, groupID, m.ExpectedEvery.Nanoseconds(), m.GracePeriod.Nanoseconds(), m.Cron, m.Timezone).Scan(&scheduleChanged, &waiting)
	if err != nil {
		return false, signalSaveError(err)
	}

	if mode == signalReconcile {
		// YAML arming applies only to creation; a reload must not change operational choices.
		m.StartImmediately = false
		if err := preserveMutedReceivers(ctx, tx, m); err != nil {
			return false, err
		}
	}

	return scheduleChanged || (waiting && m.StartImmediately), nil
}

// preserveMutedReceivers retains mutes only for assignments that remain in the desired configuration.
func preserveMutedReceivers(ctx context.Context, tx pgx.Tx, m *signal.SaveRequest) error {
	var disabled []string
	err := tx.QueryRow(ctx, `
SELECT ARRAY(SELECT receiver_id FROM signal_receivers WHERE signal_id = $1 AND NOT enabled)
`, m.ID).Scan(&disabled)
	if err != nil {
		return err
	}

	m.DisabledReceivers = nil
	for _, id := range disabled {
		if slices.Contains(m.Receivers, id) {
			m.DisabledReceivers = append(m.DisabledReceivers, id)
		}
	}
	return nil
}

// validateReceiverScope rejects receiver IDs outside the owning group or global scope.
func validateReceiverScope(ctx context.Context, tx pgx.Tx, groupID string, ids []string) error {
	var invalid bool
	err := tx.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1
    FROM unnest($2::text[]) AS requested(id)
    WHERE NOT EXISTS (
        SELECT 1
        FROM receivers r
        WHERE r.id = requested.id AND (r.group_id IS NULL OR r.group_id = $1)
    )
)
`, groupID, ids).Scan(&invalid)
	if err != nil {
		return err
	}
	if invalid {
		return signal.InvalidField("receiver", "Select receivers available to this group.")
	}
	return nil
}

// writeSignal persists static configuration and arming within the same transaction.
func writeSignal(ctx context.Context, tx pgx.Tx, groupID string, m signal.SaveRequest) (id string, baseline *time.Time, secured bool, err error) {
	if m.Labels == nil {
		m.Labels = signal.Labels{}
	}
	id, secured, err = writeSignalConfiguration(ctx, tx, groupID, m)
	if err != nil {
		return "", nil, false, err
	}
	// The configuration insert trigger has already created the runtime row.
	// Arming is explicit and does not overwrite an existing operational choice.
	baseline, err = signalBaseline(ctx, tx, id, m.StartImmediately)
	return id, baseline, secured, err
}

// writeSignalConfiguration chooses insertion or replacement of static settings.
func writeSignalConfiguration(ctx context.Context, tx pgx.Tx, groupID string, m signal.SaveRequest) (string, bool, error) {
	if m.ID == "" {
		return insertSignalConfiguration(ctx, tx, groupID, m)
	}
	return updateSignalConfiguration(ctx, tx, groupID, m)
}

// signalBaseline optionally arms a signal and reads its current scheduling baseline.
func signalBaseline(ctx context.Context, tx pgx.Tx, id string, arm bool) (*time.Time, error) {
	var baseline *time.Time
	if arm {
		err := tx.QueryRow(ctx, `
UPDATE signal_state
SET armed_at = clock_timestamp()
WHERE id = $1 AND armed_at IS NULL
RETURNING coalesce(schedule_anchor, last_ping, armed_at)
`, id).Scan(&baseline)
		if !errors.Is(err, pgx.ErrNoRows) {
			return baseline, err
		}
	}
	err := tx.QueryRow(ctx, `
SELECT coalesce(schedule_anchor, last_ping, armed_at)
FROM signal_state
WHERE id = $1
`, id).Scan(&baseline)
	return baseline, err
}

// insertSignalConfiguration creates a signal with a server-owned slug and optional alias.
func insertSignalConfiguration(ctx context.Context, tx pgx.Tx, groupID string, m signal.SaveRequest) (string, bool, error) {
	slug, alias, err := allocateSignalSlugs(ctx, tx, groupID, m)
	if err != nil {
		return "", false, err
	}
	var id string
	var secured bool
	err = tx.QueryRow(ctx, `
INSERT INTO signals (
    group_id, title, expected_every_ns, grace_period_ns, cron, timezone,
    ping_token_hash, ping_alias, description, labels, slug, max_runtime_ns,
    failure_messages, runtime_warning_ns, heartbeat_timeout_ns, progress_timeout_ns,
    success_summaries, degradation_percent, degradation_minimum_ns, degradation_consecutive, metrics
)
VALUES (
    $1, $2, $3, $4, $5, $6, CASE WHEN $7 THEN $8::bytea END,
    nullif($9, ''), $10, coalesce($11::jsonb, '{}'::jsonb), $12, $13,
    $14, $15, $16, $17, $18, $19, $20, $21, coalesce(nullif($22::jsonb, 'null'::jsonb), '[]'::jsonb)
)
RETURNING id, ping_token_hash IS NOT NULL
`,
		groupID, m.Title, m.ExpectedEvery.Nanoseconds(), m.GracePeriod.Nanoseconds(),
		m.Cron, m.Timezone, m.Secure, m.PingTokenHash, alias, m.Description, m.Labels,
		slug, m.Limits.MaxRuntime.Nanoseconds(), m.FailureMessages, m.Limits.RuntimeWarning.Nanoseconds(),
		m.Limits.HeartbeatTimeout.Nanoseconds(), m.Limits.ProgressTimeout.Nanoseconds(), m.SuccessSummaries,
		m.Degradation.Percent, m.Degradation.Minimum.Nanoseconds(), m.Degradation.Consecutive, m.Metrics,
	).Scan(&id, &secured)
	return id, secured, err
}

// updateSignalConfiguration replaces settings without modifying runtime fields.
func updateSignalConfiguration(ctx context.Context, tx pgx.Tx, groupID string, m signal.SaveRequest) (string, bool, error) {
	var id string
	var secured bool
	err := tx.QueryRow(ctx, `
UPDATE signals
SET title = $3,
    expected_every_ns = $4,
    grace_period_ns = $5,
    cron = $6,
    timezone = $7,
    ping_token_hash = CASE WHEN $8 THEN coalesce($9::bytea, ping_token_hash) END,
    ping_alias = nullif($10, ''),
    description = $11,
    labels = coalesce($12::jsonb, '{}'::jsonb),
    max_runtime_ns = $13,
    failure_messages = $14,
    runtime_warning_ns = $15,
    heartbeat_timeout_ns = $16,
    progress_timeout_ns = $17,
    success_summaries = $18,
    degradation_percent = $19,
    degradation_minimum_ns = $20,
    degradation_consecutive = $21,
    metrics = coalesce(nullif($22::jsonb, 'null'::jsonb), '[]'::jsonb)
WHERE id = $1 AND group_id = $2
RETURNING id, ping_token_hash IS NOT NULL
`,
		m.ID, groupID, m.Title, m.ExpectedEvery.Nanoseconds(), m.GracePeriod.Nanoseconds(),
		m.Cron, m.Timezone, m.Secure, m.PingTokenHash, m.PingAlias, m.Description, m.Labels,
		m.Limits.MaxRuntime.Nanoseconds(), m.FailureMessages, m.Limits.RuntimeWarning.Nanoseconds(),
		m.Limits.HeartbeatTimeout.Nanoseconds(), m.Limits.ProgressTimeout.Nanoseconds(), m.SuccessSummaries,
		m.Degradation.Percent, m.Degradation.Minimum.Nanoseconds(), m.Degradation.Consecutive, m.Metrics,
	).Scan(&id, &secured)
	return id, secured, err
}

// signalSaveError maps database conflicts to safe domain errors.
func signalSaveError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return signal.ErrUnknown
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pgErr.ConstraintName {
		case "signals_ping_token_unique":
			return signal.InvalidField("ping_token", "This token is already assigned to another signal.")
		case "signals_ping_alias_unique":
			return signal.InvalidField("ping_alias", "This ping name is already in use. Choose another name.")
		case "signals_ping_alias_format":
			return signal.InvalidField("ping_alias", "Enter a valid custom ping name.")
		}
	}
	return err
}

// updateCronDue recomputes the persisted cron deadline from the current baseline.
func updateCronDue(ctx context.Context, tx pgx.Tx, id string, schedule signal.Schedule, baseline *time.Time) error {
	var due *time.Time
	if schedule.Cron != "" && baseline != nil { // a waiting signal has no scheduling baseline
		next, err := schedule.NextCron(*baseline)
		if err != nil {
			return err
		}
		due = &next
	}
	_, err := tx.Exec(ctx, `
UPDATE signal_state
SET cron_due = $2
WHERE id = $1
`, id, due)
	return err
}

// Signals lists signals from the current group or all groups accessible to the actor.
func (s *Store) Signals(ctx context.Context) ([]signal.Record, error) {
	return s.readSignals(ctx, "", false)
}

// Signal returns one visible signal without reading every signal in its group.
func (s *Store) Signal(ctx context.Context, id string) (signal.Record, error) {
	if id == "" {
		return signal.Record{}, signal.ErrUnknown
	}
	rows, err := s.readSignals(ctx, id, false)
	if err != nil {
		return signal.Record{}, err
	}
	if len(rows) == 0 {
		return signal.Record{}, signal.ErrUnknown
	}
	return rows[0], nil
}

// SignalByPath resolves a browser slug within an authorized group.
func (s *Store) SignalByPath(ctx context.Context, path string) (signal.Record, error) {
	if path == "" || group.FromContext(ctx).GroupID == "" {
		return signal.Record{}, signal.ErrUnknown
	}
	rows, err := s.readSignals(ctx, path, true)
	if err != nil {
		return signal.Record{}, err
	}
	if len(rows) == 0 {
		return signal.Record{}, signal.ErrUnknown
	}
	return rows[0], nil
}

// readSignals shares the authorized projection for list and single-record queries.
func (s *Store) readSignals(ctx context.Context, id string, browser bool) ([]signal.Record, error) {
	scope := group.FromContext(ctx)
	if scope.Global {
		return nil, group.ErrForbidden
	}
	if scope.GroupID != "" {
		if err := requireGroup(ctx, s.db, scope.Actor, scope.GroupID, group.Viewer); err != nil {
			return nil, err
		}
	}
	editable, where, args, err := signalReadScope(ctx, scope)
	if err != nil {
		return nil, err
	}
	query := `
SELECT
    m.id,
    m.slug,
    coalesce(m.ping_alias, ''),
    m.title,
    m.description,
    m.labels,
    m.expected_every_ns,
    m.grace_period_ns,
    st.last_ping,
    m.cron,
    m.timezone,
    m.ping_token_hash IS NOT NULL,
    st.alerting,
    m.max_runtime_ns,
    m.failure_messages,
    m.success_summaries,
    m.runtime_warning_ns,
    m.heartbeat_timeout_ns,
    m.progress_timeout_ns,
    m.metrics,
    m.degradation_percent,
    m.degradation_minimum_ns,
    m.degradation_consecutive,
    CASE WHEN m.degradation_percent > 0 THEN
        coalesce((SELECT active FROM signal_degradation d WHERE d.signal_id = m.id), false)
        ELSE false END,
    (SELECT count(*) FROM signal_runs r WHERE r.signal_id = m.id AND r.outcome = 'running'
        AND r.warning_deadline <= now() AND st.pause_mode = '' AND (` + runFailureDeadline + ` IS NULL OR ` + runFailureDeadline + ` > now())),
    st.pause_mode,
    st.pause_until,
    (SELECT count(*) FROM signal_runs r WHERE r.signal_id = m.id AND r.outcome = 'running'),
    (SELECT min(started_at) FROM signal_runs r WHERE r.signal_id = m.id AND r.outcome = 'running'),
    (SELECT (extract(epoch FROM (finished_at - started_at)) * 1000000000)::bigint
     FROM signal_runs r WHERE r.signal_id = m.id AND r.started_at IS NOT NULL AND r.finished_at IS NOT NULL AND r.outcome NOT IN ('timed_out', 'stalled')
     ORDER BY finished_at DESC, id DESC LIMIT 1),
    st.failure_reason,
    coalesce((SELECT ` + runTimeoutReason + ` FROM signal_runs r WHERE r.signal_id = m.id AND r.outcome = 'running' AND ` + runFailureDeadline + ` <= now() ORDER BY ` + runFailureDeadline + `, r.id LIMIT 1), ''),
` + signalExpected + `,
    coalesce((
        SELECT jsonb_agg(jsonb_build_object(
            'id', r.id,
            'name', r.name,
            'kind', r.kind,
            'icon', r.icon,
            'disabled', NOT sr.enabled
        ) ORDER BY r.name, r.id)
        FROM signal_receivers sr
        JOIN receivers r ON r.id = sr.receiver_id
        WHERE sr.signal_id = m.id
    ), '[]'::jsonb),
    m.group_id,
    g.name,
    ` + editable + `,
    m.config_key IS NOT NULL
FROM signals m
JOIN signal_state st ON st.id = m.id
JOIN groups g ON g.id = m.group_id
` + where
	if id != "" {
		predicate, target := signalLookup(id, browser)
		query += predicate
		args = append(args, target)
	}
	query += `
ORDER BY g.name, m.title, m.id
`
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (signal.Record, error) {
		return scanSignal(row, now)
	})
}

// scanSignal decodes the persisted health state and its ordered receiver assignments.
func scanSignal(row pgx.CollectableRow, now time.Time) (signal.Record, error) {
	var m signal.Record
	var expected *time.Time
	var alerting bool
	var runtime *int64
	var runtimeReason string
	err := row.Scan(
		&m.ID,
		&m.Slug,
		&m.PingAlias,
		&m.Title,
		&m.Description,
		&m.Labels,
		(*int64)(&m.ExpectedEvery),
		(*int64)(&m.GracePeriod),
		&m.LastPing,
		&m.Cron,
		&m.Timezone,
		&m.Secure,
		&alerting,
		(*int64)(&m.Limits.MaxRuntime),
		&m.FailureMessages,
		&m.SuccessSummaries,
		(*int64)(&m.Limits.RuntimeWarning),
		(*int64)(&m.Limits.HeartbeatTimeout),
		(*int64)(&m.Limits.ProgressTimeout),
		&m.Metrics,
		&m.Degradation.Percent,
		(*int64)(&m.Degradation.Minimum),
		&m.Degradation.Consecutive,
		&m.RuntimeDegraded,
		&m.SlowCount,
		&m.PauseMode,
		&m.PauseUntil,
		&m.RunningCount,
		&m.RunningSince,
		&runtime,
		&m.FailureReason,
		&runtimeReason,
		&expected,
		&m.ReceiverBadges,
		&m.GroupID,
		&m.GroupName,
		&m.CanEdit,
		&m.Managed,
	)
	if err != nil {
		return signal.Record{}, err
	}

	// Derive the write/API identifiers from the same ordered assignment snapshot.
	m.Receivers = make([]string, 0, len(m.ReceiverBadges))
	m.DisabledReceivers = make([]string, 0, len(m.ReceiverBadges))
	for _, badge := range m.ReceiverBadges {
		m.Receivers = append(m.Receivers, badge.ID)
		if badge.Disabled {
			m.DisabledReceivers = append(m.DisabledReceivers, badge.ID)
		}
	}
	slices.Sort(m.DisabledReceivers)

	if runtime != nil {
		duration := time.Duration(*runtime).Round(time.Millisecond)
		m.LastRuntime = &duration
	}
	m.ApplyHealth(signal.HealthObservation{
		Now:            now,
		Expected:       expected,
		Alerting:       alerting,
		RuntimeOverdue: runtimeReason != "",
		RuntimeReason:  runtimeReason,
	})
	return m, nil
}

// Receivers lists safe receiver metadata for an authorized group or global administration.
func (s *Store) Receivers(ctx context.Context) ([]signal.ReceiverMetadata, error) {
	return s.readReceivers(ctx, "")
}

// ReceiverMetadata returns one visible receiver without loading its encrypted settings.
func (s *Store) ReceiverMetadata(ctx context.Context, id string) (signal.ReceiverMetadata, error) {
	if id == "" {
		return signal.ReceiverMetadata{}, signal.ErrUnknown
	}
	rows, err := s.readReceivers(ctx, id)
	if err != nil {
		return signal.ReceiverMetadata{}, err
	}
	if len(rows) == 0 {
		return signal.ReceiverMetadata{}, signal.ErrUnknown
	}
	return rows[0], nil
}

// readReceivers selects non-sensitive metadata in the requested receiver scope.
func (s *Store) readReceivers(ctx context.Context, id string) ([]signal.ReceiverMetadata, error) {
	scope := group.FromContext(ctx)
	editable, err := s.receiverEditPermission(ctx, scope)
	if err != nil {
		return nil, err
	}

	query := `
SELECT
    id,
    slug,
    kind,
    coalesce(group_id, ''),
    name,
    description,
    icon,
    skip_missing,
    skip_restored,
    ($3 AND (group_id IS NOT NULL OR $2)),
    config_key IS NOT NULL
FROM receivers
WHERE (group_id IS NULL OR (NOT $2 AND group_id = $1))
`
	args := []any{scope.GroupID, scope.Global, editable}
	if id != "" {
		query += `
AND id = $4
`
		args = append(args, id)
	}
	query += `
ORDER BY group_id NULLS FIRST, name, id
`
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (signal.ReceiverMetadata, error) {
		var r signal.ReceiverMetadata
		err := row.Scan(
			&r.ID,
			&r.Slug,
			&r.Kind,
			&r.GroupID,
			&r.Name,
			&r.Description,
			&r.Icon,
			&r.SkipMissing,
			&r.SkipRestored,
			&r.CanEdit,
			&r.Managed,
		)
		return r, err
	})
}

// Receiver decrypts settings only for a writer in the receiver's actual owning scope.
func (s *Store) Receiver(ctx context.Context, id string) (signal.Receiver, error) {
	return s.receiver(ctx, s.db, id, false)
}

// ReceiverByPath loads settings only in the authorized owning scope.
func (s *Store) ReceiverByPath(ctx context.Context, path string) (signal.Receiver, error) {
	return s.receiver(ctx, s.db, path, true)
}

// receiver loads authorized settings using the supplied database snapshot.
func (s *Store) receiver(ctx context.Context, db organizationQuery, id string, browser bool) (signal.Receiver, error) {
	scope := group.FromContext(ctx)
	if apitoken.FromContext(ctx).TokenID != "" {
		return signal.Receiver{}, group.ErrForbidden
	}
	if err := authorizeReceiverWrite(ctx, db, scope); err != nil {
		return signal.Receiver{}, err
	}
	var r signal.Receiver
	var sealed []byte
	err := db.QueryRow(ctx, `
SELECT
    id,
    slug,
    kind,
    encrypted_settings,
    coalesce(group_id, ''),
    name,
    description,
    icon,
    skip_missing,
    skip_restored,
    config_key IS NOT NULL
FROM receivers
WHERE (CASE WHEN $3::boolean THEN slug = $1 ELSE id = $1 END) AND group_id IS NOT DISTINCT FROM nullif($2, '')
`, id, scope.GroupID, browser).Scan(
		&r.ID,
		&r.Slug,
		&r.Kind,
		&sealed,
		&r.GroupID,
		&r.Name,
		&r.Description,
		&r.Icon,
		&r.SkipMissing,
		&r.SkipRestored,
		&r.Managed,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return signal.Receiver{}, signal.ErrUnknown
	}
	if err != nil {
		return signal.Receiver{}, err
	}
	if err := s.openReceiver(&r, sealed); err != nil {
		return signal.Receiver{}, err
	}
	r.CanEdit = true
	return r, nil
}

// Events returns recent history only for the current actor's accessible groups.
func (s *Store) Events(ctx context.Context) ([]signal.Event, error) {
	return s.events(ctx, "")
}

// EventsForSignal returns recent history for one signal in the authorized group.
func (s *Store) EventsForSignal(ctx context.Context, id string) ([]signal.Event, error) {
	scope := group.FromContext(ctx)
	if scope.GroupID == "" || id == "" {
		return nil, group.ErrForbidden
	}
	return s.events(ctx, id)
}

// events queries recent history with an optional signal filter before applying the limit.
func (s *Store) events(ctx context.Context, id string) ([]signal.Event, error) {
	scope := group.FromContext(ctx)
	if scope.Global {
		return nil, group.ErrForbidden
	}
	if scope.GroupID != "" {
		if err := requireGroup(ctx, s.db, scope.Actor, scope.GroupID, group.Viewer); err != nil {
			return nil, err
		}
	}
	_, where, args, err := signalReadScope(ctx, scope)
	if err != nil {
		return nil, err
	}
	query := `
SELECT
    e.signal_id,
    e.kind,
    e.occurred_at,
    g.name,
    m.title
FROM signal_activity e
JOIN signals m ON m.id = e.signal_id
JOIN groups g ON g.id = m.group_id
` + where + `
AND ($3::boolean OR m.id = $4::text::uuid)
AND e.kind IN (
    'ping', 'missing', 'restored', 'runtime_warning', 'runtime_degraded',
    'runtime_recovered', 'runtime_baseline_reset', 'metric_failed', 'metric_recovered'
)
ORDER BY e.id DESC
LIMIT $5
`
	rows, err := s.db.Query(ctx, query, append(args, id == "", signalIDParameter(id), historyEventLimit)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (signal.Event, error) {
		var e signal.Event
		err := row.Scan(
			&e.SignalID,
			&e.Kind,
			&e.At,
			&e.GroupName,
			&e.Title,
		)
		return e, err
	})
}

// receiverEditPermission authorizes listing and determines whether receiver settings can be edited.
func (s *Store) receiverEditPermission(ctx context.Context, scope group.Scope) (bool, error) {
	if scope.Global {
		return s.globalReceiverEditPermission(ctx, scope)
	}

	role, err := s.GroupRole(ctx, scope.Actor, scope.GroupID)
	if err != nil {
		return false, err
	}

	if !role.Allows(group.Viewer) {
		return false, group.ErrForbidden
	}

	return role.Allows(group.Member), nil
}

// globalReceiverEditPermission checks global access before considering token write permission.
func (s *Store) globalReceiverEditPermission(ctx context.Context, scope group.Scope) (bool, error) {
	if err := authorizeReceiverWrite(ctx, s.db, scope); err != nil {
		return false, err
	}

	return !apitoken.FromContext(ctx).ReadOnly, nil
}

// signalReadScope selects a fixed query fragment for browser or machine identities.
func signalReadScope(ctx context.Context, scope group.Scope) (editable, where string, args []any, err error) {
	principal := apitoken.FromContext(ctx)
	if principal.TokenID != "" {
		return tokenSignalReadScope(principal, scope)
	}
	return "(u.is_admin OR coalesce(gm.role IN ('manager', 'member'), false))", `
CROSS JOIN local_users u
LEFT JOIN group_members gm ON gm.group_id = g.id AND gm.user_id = u.id
WHERE u.username = $1
    AND u.enabled
    AND (u.is_admin OR gm.role IS NOT NULL)
    AND ($2 = '' OR m.group_id = $2)
`, []any{scope.Actor, scope.GroupID}, nil
}

// tokenSignalReadScope restricts machine queries to a concrete authorized group.
func tokenSignalReadScope(principal apitoken.Principal, scope group.Scope) (editable, where string, args []any, err error) {
	if scope.GroupID == "" {
		return "", "", nil, group.ErrForbidden
	}
	return "(access.role IN ('manager','member'))", `
JOIN (
` + tokenGroupSQL + `) access ON access.id = m.group_id
WHERE m.group_id = $2
`, []any{principal.TokenID, scope.GroupID}, nil
}
