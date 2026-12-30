package postgres

import (
	"context"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/jackc/pgx/v5"
)

const (
	// storageScanTimeout defines the storage scan timeout.
	storageScanTimeout = 2 * time.Second
)

// sampleStorage records at most one sample per hour on the maintenance leader.
// Diagnostics are best effort and must not change the outcome of a committed pass.
func sampleStorage(ctx context.Context, conn *pgx.Conn) {
	_, _ = conn.Exec(ctx, `
WITH expired AS (
    DELETE FROM storage_samples WHERE sampled_at < now() - interval '7 days'
)
INSERT INTO storage_samples (sampled_at, bytes)
SELECT now(), pg_database_size(current_database())
WHERE NOT EXISTS (
    SELECT FROM storage_samples WHERE sampled_at > now() - interval '1 hour'
)
`)
}

// Storage reads catalog estimates on demand. Only an explicit scan reads event rows.
func (s *Store) Storage(ctx context.Context, scan bool) (maintenance.Storage, error) {
	var result maintenance.Storage
	err := s.db.QueryRow(ctx, `
WITH current_size AS MATERIALIZED (
    SELECT pg_database_size(current_database()) AS bytes
)
SELECT pg_size_pretty(c.bytes),
       coalesce((
           SELECT pg_size_pretty(round((c.bytes - h.bytes)::numeric * 86400 /
                                       extract(epoch FROM now() - h.sampled_at))::bigint)
           FROM storage_samples h
           WHERE h.sampled_at <= now() - interval '24 hours'
           ORDER BY h.sampled_at DESC LIMIT 1
       ), '')
FROM current_size c
`).Scan(&result.Size, &result.DailyChange)
	if err != nil {
		return result, err
	}

	rows, err := s.db.Query(ctx, `
SELECT t.label, pg_stat_get_live_tuples(t.relation), pg_size_pretty(pg_total_relation_size(t.relation))
FROM (VALUES
    ('Availability intervals', 'availability_archive'::regclass),
    ('Metric chunks', 'signal_metric_history'::regclass),
    ('Cleanup queue', 'history_queue'::regclass),
    ('Ping chunks', 'signal_pings'::regclass),
    ('Signal events', 'signal_events'::regclass),
    ('Executions', 'signal_runs'::regclass),
    ('Notifications', 'notification_deliveries'::regclass),
    ('Delivery attempts', 'delivery_attempts'::regclass),
    ('Pending deliveries', 'deliveries'::regclass),
    ('Pauses', 'signal_pauses'::regclass)
) AS t(label, relation)
ORDER BY pg_total_relation_size(t.relation) DESC, t.label
`)
	if err != nil {
		return result, err
	}
	result.Tables, err = pgx.CollectRows(rows, pgx.RowToStructByPos[maintenance.TableStorage])
	if err != nil || !scan {
		return result, err
	}

	scanCtx, cancel := context.WithTimeout(ctx, storageScanTimeout)
	defer cancel()
	result.Scanned = true
	result.ScanFailed = s.db.QueryRow(scanCtx, "SELECT min(occurred_at) FROM signal_activity").Scan(&result.Oldest) != nil
	return result, nil
}
