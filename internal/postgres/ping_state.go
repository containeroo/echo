package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/containeroo/echo/internal/signal"
)

// pingState is the minimal locked snapshot for ordinary ping ingestion.
type pingState struct {
	// id identifies the signal independently of its public alias.
	id pgtype.UUID
	// alias is the optional public ping alias.
	alias string
	// digest authenticates secured signals.
	digest []byte
	// alerting identifies a persisted outage.
	alerting bool
	// schedule determines health and the next cron occurrence.
	schedule signal.Schedule
	// due is the expected check-in before the grace period.
	due *time.Time
	// pauseMode identifies suspended monitoring.
	pauseMode signal.PauseMode
	// standalone indicates that no execution needs correlation after locking.
	standalone bool
	// candidate is the one-based index of this signal's authenticated group, or zero if absent.
	candidate int
}

// pingStateColumns selects only fields required by ordinary reports.
const pingStateColumns = `
id, coalesce(ping_alias, ''), ping_token_hash, alerting,
expected_every_ns, grace_period_ns, cron, timezone,
(` + signalExpected + `), pause_mode, ` + standaloneEligibility

// scanPingState decodes a locked ordinary-ping snapshot into batch-owned storage.
func scanPingState(row pgx.Row, state *pingState) error {
	return row.Scan(
		&state.id,
		&state.alias,
		&state.digest,
		&state.alerting,
		(*int64)(&state.schedule.ExpectedEvery),
		(*int64)(&state.schedule.GracePeriod),
		&state.schedule.Cron,
		&state.schedule.Timezone,
		&state.due,
		&state.pauseMode,
		&state.standalone,
	)
}

// loadBatchStates reads only the signals locked by the preceding statement.
func loadBatchStates(
	ctx context.Context,
	conn *pgx.Conn,
	locked pgtype.FlatArray[pgtype.UUID],
) (map[string]*pingState, error) {
	states := make(map[string]*pingState, len(locked)*2)

	err := scanBatchStates(ctx, conn, locked, func(state *pingState) {
		addBatchAddress(states, state.id.String(), state)
		if state.alias != "" {
			addBatchAddress(states, state.alias, state)
		}
	})

	return states, err
}

// scanBatchStates reads fresh snapshots and passes each to the address index.
func scanBatchStates(
	ctx context.Context,
	conn *pgx.Conn,
	locked pgtype.FlatArray[pgtype.UUID],
	add func(*pingState),
) error {
	if len(locked) == 0 {
		return nil
	}

	// A preceding report may have changed state while the lock statement waited.
	// Only read the canonical IDs actually locked, using a fresh statement snapshot.
	rows, err := conn.Query(ctx, `SELECT `+pingStateColumns+`
FROM signals JOIN signal_state USING (id)
WHERE id = ANY($1::uuid[])
`, locked)
	if err != nil {
		return err
	}
	defer rows.Close()

	// Allocate snapshots together; addresses referencing the same signal share its snapshot.
	snapshots := make([]pingState, 0, len(locked))
	for rows.Next() {
		snapshots = append(snapshots, pingState{})
		state := &snapshots[len(snapshots)-1]
		if err := scanPingState(rows, state); err != nil {
			return err
		}
		add(state)
	}
	return rows.Err()
}

// addBatchAddress marks ambiguous addresses so they can use the original resolver.
func addBatchAddress(states map[string]*pingState, address string, state *pingState) {
	if previous, exists := states[address]; exists && previous != state {
		states[address] = nil
		return
	}

	states[address] = state
}

// pingStateIndex indexes canonical IDs without formatting UUID strings.
type pingStateIndex struct {
	// ids contains canonical IDs and canonical-shaped aliases.
	ids map[uuid.UUID]*pingState
	// aliases contains noncanonical aliases, allocated only when present.
	aliases map[string]*pingState
}

// add indexes a snapshot and preserves ambiguous address detection.
func (index *pingStateIndex) add(state *pingState) {
	addPingState(index.ids, state.id.Bytes, state)

	if state.alias == "" {
		return
	}

	if id, ok := signal.ParseCanonicalID(state.alias); ok {
		addPingState(index.ids, [16]byte(id), state)
		return
	}

	if index.aliases == nil {
		index.aliases = make(map[string]*pingState)
	}

	addPingState(index.aliases, state.alias, state)
}

// addPingState marks conflicting keys as ambiguous.
func addPingState[K comparable](states map[K]*pingState, key K, state *pingState) {
	if previous, exists := states[key]; exists && previous != state {
		states[key] = nil
		return
	}
	states[key] = state
}

// lookup resolves an address and distinguishes missing from ambiguous targets.
func (index *pingStateIndex) lookup(address string) (*pingState, bool) {
	if id, ok := signal.ParseCanonicalID(address); ok {
		state, exists := index.ids[id]
		return state, exists
	}

	state, exists := index.aliases[address]

	return state, exists
}
