package postgres

import (
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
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
		&state.id, &state.alias, &state.digest, &state.alerting,
		(*int64)(&state.schedule.ExpectedEvery), (*int64)(&state.schedule.GracePeriod),
		&state.schedule.Cron, &state.schedule.Timezone, &state.due, &state.pauseMode, &state.standalone,
	)
}
