package postgres

import (
	"context"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"
)

// pingChunkSize must match the timestamps constraint in migration 014.
const pingChunkSize = 16

// batchPingSQL expects one row per signal, with duplicate reports folded into the count.
var batchPingSQL = fmt.Sprintf(writePingSQL,
	"unnest($1::uuid[], $2::timestamptz[], $3::timestamptz[], $4::integer[])", pingChunkSize, math.MaxInt64)

// singlePingSQL reserves one position for a synchronous report.
var singlePingSQL = fmt.Sprintf(writePingSQL,
	"(VALUES ($1::uuid, $2::timestamptz, $3::timestamptz, 1))", pingChunkSize, math.MaxInt64)

// writePingSQL reserves consecutive positions per signal. A batch can wrap the
// ring, so group by slot before inserting to avoid updating the same row twice.
const writePingSQL = `
WITH policy AS MATERIALIZED (
    -- With no count limit, use the full sequence range so slots never wrap.
    SELECT coalesce(nullif(ping_capacity, 0)::bigint, %[3]d) AS capacity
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
    FROM %[1]s AS ping(signal_id, occurred_at, cron_due, reports)
    WHERE s.id = ping.signal_id AND (s.last_ping IS NULL OR s.last_ping <= ping.occurred_at)
    RETURNING s.id, s.last_ping, s.ping_sequence, ping.reports
), pending AS MATERIALIZED (
    SELECT a.id, grouped.slot, grouped.latest, array_fill(a.last_ping, ARRAY[grouped.entries]),
           ARRAY(SELECT nextval('signal_events_id_seq') FROM generate_series(1, grouped.entries))
    FROM advanced a CROSS JOIN policy
    CROSS JOIN LATERAL (
        SELECT (mod(n - 1, policy.capacity) / %[2]d) AS slot,
               max(n) AS latest, count(*)::integer AS entries
        FROM generate_series(a.ping_sequence - least(a.reports, policy.capacity) + 1, a.ping_sequence) n
        GROUP BY 1
    ) grouped
), stored AS (
    INSERT INTO signal_pings AS p (signal_id, slot, sequence, timestamps, event_ids)
    SELECT * FROM pending
    ON CONFLICT (signal_id, slot) DO UPDATE
    SET sequence = excluded.sequence,
        -- Slice both arrays at the same offset so each timestamp keeps its cursor ID.
        (timestamps, event_ids) = (
            SELECT stamps[first_entry:], ids[first_entry:]
            FROM (
                SELECT p.timestamps || excluded.timestamps AS stamps,
                       p.event_ids || excluded.event_ids AS ids,
                       least(%[2]d, capacity - p.slot * %[2]d) AS slot_size
                FROM policy
            ) merged
            CROSS JOIN LATERAL (
                SELECT greatest(1, cardinality(stamps) - slot_size + 1)::integer AS first_entry
            ) bounds
        )
    RETURNING 1
)
SELECT coalesce(sum(reports), 0), (SELECT count(*) FROM pending), (SELECT count(*) FROM stored)
FROM advanced
`

// ringWriter lets batch and synchronous callers use their existing transaction.
type ringWriter interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

// writeRing checks report and slot counts separately because one slot can hold several reports.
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
