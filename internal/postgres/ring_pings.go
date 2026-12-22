package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ringPingSQL allocates one contiguous range per locked signal, including
// repeated reports in a batch. Never silently reorder a backdated report.
const ringPingSQL = `
WITH policy AS MATERIALIZED (
    SELECT coalesce(nullif(ping_capacity, 0)::bigint, 9223372036854775807) AS capacity
    FROM maintenance_status WHERE singleton
), advanced AS (
    UPDATE signal_state AS s
    SET last_ping = ping.occurred_at,
        schedule_anchor = NULL,
        cron_due = ping.cron_due,
        alerting = false,
        missing_since = NULL,
        last_failure_at = NULL,
        failure_reason = '',
        ping_sequence = s.ping_sequence + ping.reports
    FROM `

// ringAdvanceSQL returns each sequence allocation without another state lookup.
const ringAdvanceSQL = `
        AS ping(signal_id, occurred_at, cron_due, reports)
    WHERE s.id = ping.signal_id AND (s.last_ping IS NULL OR s.last_ping <= ping.occurred_at)
    RETURNING s.id, s.last_ping, s.ping_sequence, ping.reports
)
`

// ringBatchInput accepts the same aligned, authenticated groups as the normal batch.
const ringBatchInput = ringPingSQL + `
    unnest($1::uuid[], $2::timestamptz[], $3::timestamptz[], $4::integer[])
` + ringAdvanceSQL

// ringSingleInput records individual retries and nonbatched ordinary successes.
const ringSingleInput = ringPingSQL + `
    (VALUES ($1::uuid, $2::timestamptz, $3::timestamptz, 1))
` + ringAdvanceSQL

// batchPingSQL advances all authenticated groups in one statement.
const batchPingSQL = ringBatchInput + chunkRowsSQL

// singlePingSQL uses the same allocation for unbatched reports.
const singlePingSQL = ringSingleInput + chunkRowsSQL

// chunkRowsSQL coalesces a signal's reports by slot before upsert. All reports in
// one group share a timestamp. Arrays retain the newest values in arrival order.
const chunkRowsSQL = `
, pending AS MATERIALIZED (
    SELECT a.id, grouped.slot, grouped.latest, array_fill(a.last_ping, ARRAY[grouped.entries]),
           ARRAY(SELECT nextval('signal_events_id_seq') FROM generate_series(1, grouped.entries))
    FROM advanced a CROSS JOIN policy
    CROSS JOIN LATERAL (
        SELECT (mod(n - 1, policy.capacity) / 16) AS slot,
               max(n) AS latest, count(*)::integer AS entries
        FROM generate_series(a.ping_sequence - least(a.reports, policy.capacity) + 1, a.ping_sequence) n
        GROUP BY 1
    ) grouped
), stored AS (
    INSERT INTO signal_pings AS p (signal_id, slot, sequence, timestamps, event_ids)
    SELECT * FROM pending
    ON CONFLICT (signal_id, slot) DO UPDATE
    SET sequence = excluded.sequence,
        timestamps = (p.timestamps || excluded.timestamps)[
            greatest(1, cardinality(p.timestamps) + cardinality(excluded.timestamps)
                        - least(16, (SELECT capacity FROM policy) - p.slot * 16) + 1)::integer :],
        event_ids = (p.event_ids || excluded.event_ids)[
            greatest(1, cardinality(p.event_ids) + cardinality(excluded.event_ids)
                        - least(16, (SELECT capacity FROM policy) - p.slot * 16) + 1)::integer :]
    RETURNING 1
)
` + ringResultSQL

// ringResultSQL checks physical writes separately from logical acknowledgements.
const ringResultSQL = `
SELECT coalesce(sum(reports), 0), (SELECT count(*) FROM pending), (SELECT count(*) FROM stored)
FROM advanced
`

// ringWriter executes a single atomic history write on a transaction or connection.
type ringWriter interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

// writeRing rejects incomplete state or slot writes before committing any report.
func writeRing(ctx context.Context, conn ringWriter, query string, expected int, args ...any) error {
	var reports, pending, stored int64
	if err := conn.QueryRow(ctx, query, args...).Scan(&reports, &pending, &stored); err != nil {
		return err
	}

	if pending == 0 || pending != stored {
		return fmt.Errorf("ring wrote %d of %d pending slots", stored, pending)
	}

	return checkPingRows("ring ping history", reports, expected)
}
