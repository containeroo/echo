package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"github.com/containeroo/echo/test/benchmark/internal/docker"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// postgresSnapshotSQL captures cumulative statistics and physical sizes without scanning user rows.
// Optional statistics introduced after PostgreSQL 17 are omitted rather than reported as zero.
const postgresSnapshotSQL = `
WITH wal_io AS (
    SELECT sum(writes) AS writes, sum(write_time) AS write_time,
           sum(fsyncs) AS fsyncs, sum(fsync_time) AS fsync_time,
           string_agg(backend_type || ':' || context || ':' || coalesce(stats_reset::text, ''),
                      ',' ORDER BY backend_type, context) AS resets
    FROM pg_stat_io WHERE object = 'wal'
)
SELECT jsonb_build_object(
    'settings', (SELECT jsonb_object_agg(name, setting || coalesce(unit, ''))
        FROM pg_settings WHERE name IN (
            'server_version', 'block_size', 'wal_compression', 'max_wal_size', 'min_wal_size',
            'checkpoint_timeout', 'checkpoint_completion_target', 'shared_buffers',
            'fsync', 'full_page_writes', 'synchronous_commit', 'autovacuum', 'track_counts',
            'track_wal_io_timing', 'wal_sync_method'
        )),
    'resets', jsonb_build_object(
        'wal', w.stats_reset,
        'wal_io', coalesce(i.resets, ''),
        'checkpointer', c.stats_reset,
        'database', (SELECT stats_reset FROM pg_stat_database WHERE datname = current_database())
    ),
    'counters', jsonb_strip_nulls(jsonb_build_object(
        'wal_records', w.wal_records,
        'wal_fpi', w.wal_fpi,
        'wal_bytes', w.wal_bytes,
        'wal_fpi_bytes', to_jsonb(w)->'wal_fpi_bytes',
        'wal_buffers_full', w.wal_buffers_full,
        'wal_writes', coalesce(to_jsonb(w)->'wal_write', to_jsonb(i)->'writes'),
        'wal_syncs', coalesce(to_jsonb(w)->'wal_sync', to_jsonb(i)->'fsyncs'),
        'wal_write_ms', CASE WHEN current_setting('track_wal_io_timing') = 'on'
            THEN coalesce(to_jsonb(w)->'wal_write_time', to_jsonb(i)->'write_time') END,
        'wal_sync_ms', CASE WHEN current_setting('track_wal_io_timing') = 'on'
            THEN coalesce(to_jsonb(w)->'wal_sync_time', to_jsonb(i)->'fsync_time') END,
        'checkpoints_timed', c.num_timed,
        'checkpoints_requested', c.num_requested,
        'checkpoints_completed', to_jsonb(c)->'num_done',
        'checkpoint_write_ms', c.write_time,
        'checkpoint_sync_ms', c.sync_time,
        'checkpoint_buffers_written', c.buffers_written
    )),
    'tables', (SELECT coalesce(jsonb_object_agg(t.schemaname || '.' || t.relname,
        jsonb_build_object(
            'reset', to_jsonb(t)->>'stats_reset',
            'counters', jsonb_build_object(
                'n_tup_ins', t.n_tup_ins,
                'n_tup_upd', t.n_tup_upd,
                'n_tup_del', t.n_tup_del,
                'n_tup_hot_upd', t.n_tup_hot_upd,
                'n_tup_newpage_upd', t.n_tup_newpage_upd,
                'vacuum_count', t.vacuum_count,
                'autovacuum_count', t.autovacuum_count,
                'analyze_count', t.analyze_count,
                'autoanalyze_count', t.autoanalyze_count
            ),
            'live_tuples', t.n_live_tup,
            'dead_tuples', t.n_dead_tup,
            'heap_bytes', pg_relation_size(t.relid),
            'table_bytes', pg_table_size(t.relid),
            'index_bytes', pg_indexes_size(t.relid),
            'total_bytes', pg_total_relation_size(t.relid),
            'indexes', (SELECT coalesce(jsonb_object_agg(i.indexrelname, pg_relation_size(i.indexrelid)), '{}'::jsonb)
                FROM pg_stat_user_indexes i WHERE i.relid = t.relid)
        )), '{}'::jsonb) FROM pg_stat_user_tables t)
)
FROM pg_stat_wal w CROSS JOIN pg_stat_checkpointer c CROSS JOIN wal_io i`

// Snapshot holds absolute PostgreSQL observations at one measurement boundary.
type Snapshot struct {
	// Settings contains effective server configuration values and units.
	Settings map[string]string `json:"settings"`
	// Resets identifies the last reset of each cluster-wide statistics view.
	Resets map[string]string `json:"resets"`
	// Counters contains absolute WAL and checkpoint statistics.
	Counters map[string]float64 `json:"counters"`
	// Tables contains per-relation counters, estimated row counts and physical sizes.
	Tables map[string]benchreport.TableSnapshot `json:"tables"`
}

// TakeSnapshot retrieves a fresh statistics snapshot from a separate diagnostic connection.
func TakeSnapshot(ctx context.Context, container string) (*Snapshot, error) {
	output, err := docker.Output(
		ctx,
		"exec",
		container,
		"psql",
		"-X",
		"-qAt",
		"-v",
		"ON_ERROR_STOP=1",
		"-U",
		"postgres",
		"-d",
		"postgres",
		"-c",
		postgresSnapshotSQL,
	)
	if err != nil {
		return nil, fmt.Errorf("PostgreSQL statistics (requires PostgreSQL 17 or newer): %w", err)
	}
	return decodePostgresSnapshot(output)
}

// decodePostgresSnapshot validates that the required statistics and durability settings are present.
func decodePostgresSnapshot(output []byte) (*Snapshot, error) {
	var snapshot Snapshot
	if err := json.Unmarshal(output, &snapshot); err != nil {
		return nil, fmt.Errorf("decode PostgreSQL statistics: %w", err)
	}
	if len(snapshot.Tables) == 0 || snapshot.Settings["server_version"] == "" {
		return nil, errors.New("incomplete PostgreSQL statistics snapshot")
	}
	for _, key := range []string{
		"wal_records",
		"wal_fpi",
		"wal_bytes",
		"checkpoints_requested",
		"checkpoints_timed",
		"checkpoint_write_ms",
		"checkpoint_sync_ms",
	} {
		if _, ok := snapshot.Counters[key]; !ok {
			return nil, fmt.Errorf("missing PostgreSQL statistic %s", key)
		}
	}
	for _, key := range []string{"fsync", "full_page_writes", "synchronous_commit", "track_counts"} {
		if snapshot.Settings[key] != "on" {
			return nil, fmt.Errorf("benchmark requires PostgreSQL %s=on", key)
		}
	}
	return &snapshot, nil
}

// postgresCounterDeltas rejects disappearing statistics and detectable counter resets.
func postgresCounterDeltas(before, after map[string]float64) (map[string]float64, error) {
	if len(before) != len(after) {
		return nil, errors.New("PostgreSQL statistic set changed during benchmark")
	}
	deltas := make(map[string]float64, len(before))
	for key, first := range before {
		last, ok := after[key]
		if !ok || first < 0 || last < first {
			return nil, fmt.Errorf("PostgreSQL statistic %s disappeared or decreased", key)
		}
		deltas[key] = last - first
	}
	return deltas, nil
}

// Difference computes measured activity without subtracting estimated row counts as counters.
func Difference(before, after *Snapshot) (*benchreport.PostgresDiagnostics, error) {
	if before == nil || after == nil {
		return nil, errors.New("missing PostgreSQL statistics snapshot")
	}
	if !maps.Equal(before.Settings, after.Settings) || !maps.Equal(before.Resets, after.Resets) {
		return nil, errors.New("PostgreSQL settings or statistics reset changed during benchmark")
	}
	counters, err := postgresCounterDeltas(before.Counters, after.Counters)
	if err != nil {
		return nil, err
	}
	if len(before.Tables) != len(after.Tables) {
		return nil, errors.New("PostgreSQL table set changed during benchmark")
	}
	report := &benchreport.PostgresDiagnostics{
		Settings: after.Settings,
		Counters: counters,
		Tables:   make(map[string]benchreport.PostgresTableDiagnostics, len(after.Tables)),
	}
	for name, first := range before.Tables {
		last, ok := after.Tables[name]
		if !ok || first.Reset != last.Reset {
			return nil, fmt.Errorf("PostgreSQL table %s disappeared or its statistics were reset", name)
		}
		deltas, err := postgresCounterDeltas(first.Counters, last.Counters)
		if err != nil {
			return nil, fmt.Errorf("PostgreSQL table %s: %w", name, err)
		}
		report.Tables[name] = benchreport.PostgresTableDiagnostics{
			Counters: deltas,
			Before:   first,
			After:    last,
		}
	}
	return report, nil
}
