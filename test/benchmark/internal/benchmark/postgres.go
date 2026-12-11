package benchmark

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
)

// postgresSnapshotSQL captures cumulative statistics and physical sizes without scanning user rows.
// Optional statistics introduced after PostgreSQL 17 are omitted rather than reported as zero.
const postgresSnapshotSQL = `
SELECT jsonb_build_object(
    'settings', (SELECT jsonb_object_agg(name, setting || coalesce(unit, ''))
        FROM pg_settings WHERE name IN (
            'server_version', 'block_size', 'wal_compression', 'max_wal_size', 'min_wal_size',
            'checkpoint_timeout', 'checkpoint_completion_target', 'shared_buffers',
            'fsync', 'full_page_writes', 'synchronous_commit', 'autovacuum', 'track_counts'
        )),
    'resets', jsonb_build_object(
        'wal', w.stats_reset,
        'checkpointer', c.stats_reset,
        'database', (SELECT stats_reset FROM pg_stat_database WHERE datname = current_database())
    ),
    'counters', jsonb_strip_nulls(jsonb_build_object(
        'wal_records', w.wal_records,
        'wal_fpi', w.wal_fpi,
        'wal_bytes', w.wal_bytes,
        'wal_fpi_bytes', to_jsonb(w)->'wal_fpi_bytes',
        'wal_buffers_full', w.wal_buffers_full,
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
FROM pg_stat_wal w CROSS JOIN pg_stat_checkpointer c`

// postgresSnapshot holds absolute PostgreSQL observations at one measurement boundary.
type postgresSnapshot struct {
	// Settings contains effective server configuration values and units.
	Settings map[string]string `json:"settings"`
	// Resets identifies the last reset of each cluster-wide statistics view.
	Resets map[string]string `json:"resets"`
	// Counters contains absolute WAL and checkpoint statistics.
	Counters map[string]float64 `json:"counters"`
	// Tables contains per-relation counters, estimated row counts and physical sizes.
	Tables map[string]postgresTableSnapshot `json:"tables"`
}

// postgresTableSnapshot contains cumulative activity and instantaneous relation sizes.
type postgresTableSnapshot struct {
	// Reset identifies the last reset when supported by the server.
	Reset string `json:"reset,omitempty"`
	// Counters contains cumulative tuple and maintenance activity.
	Counters map[string]float64 `json:"counters"`
	// LiveTuples is PostgreSQL's estimated live row count.
	LiveTuples int64 `json:"live_tuples"`
	// DeadTuples is PostgreSQL's estimated dead row count.
	DeadTuples int64 `json:"dead_tuples"`
	// HeapBytes measures the main relation fork.
	HeapBytes int64 `json:"heap_bytes"`
	// TableBytes includes table auxiliary forks and TOAST, excluding indexes of the main table.
	TableBytes int64 `json:"table_bytes"`
	// IndexBytes measures all indexes of the main table.
	IndexBytes int64 `json:"index_bytes"`
	// TotalBytes measures the table and associated storage.
	TotalBytes int64 `json:"total_bytes"`
	// Indexes contains individual index main-fork sizes.
	Indexes map[string]int64 `json:"indexes"`
}

// PostgresDiagnostics records measured counter deltas and relation observations before and after load.
type PostgresDiagnostics struct {
	// Settings contains the effective server configuration throughout the measurement.
	Settings map[string]string `json:"settings"`
	// Counters contains WAL and checkpoint deltas, with time measured in milliseconds.
	Counters map[string]float64 `json:"counter_deltas"`
	// Tables contains per-table measured activity and allocation changes.
	Tables map[string]PostgresTableDiagnostics `json:"tables"`
}

// PostgresTableDiagnostics separates cumulative activity from instantaneous row and size observations.
type PostgresTableDiagnostics struct {
	// Counters contains measured tuple and maintenance activity.
	Counters map[string]float64 `json:"counter_deltas"`
	// Before contains estimated row counts and absolute sizes at the initial boundary.
	Before postgresTableSnapshot `json:"before"`
	// After contains estimated row counts and absolute sizes at the final boundary.
	After postgresTableSnapshot `json:"after"`
}

// takePostgresSnapshot retrieves a fresh statistics snapshot from a separate diagnostic connection.
func takePostgresSnapshot(ctx context.Context, container string) (*postgresSnapshot, error) {
	output, err := dockerOutput(ctx, "exec", container, "psql", "-X", "-qAt", "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-d", "postgres", "-c", postgresSnapshotSQL)
	if err != nil {
		return nil, fmt.Errorf("PostgreSQL statistics (requires PostgreSQL 17 or newer): %w", err)
	}
	return decodePostgresSnapshot(output)
}

// decodePostgresSnapshot validates that the required statistics and durability settings are present.
func decodePostgresSnapshot(output []byte) (*postgresSnapshot, error) {
	var snapshot postgresSnapshot
	if err := json.Unmarshal(output, &snapshot); err != nil {
		return nil, fmt.Errorf("decode PostgreSQL statistics: %w", err)
	}
	if len(snapshot.Tables) == 0 || snapshot.Settings["server_version"] == "" {
		return nil, errors.New("incomplete PostgreSQL statistics snapshot")
	}
	for _, key := range []string{"wal_records", "wal_fpi", "wal_bytes", "checkpoints_requested", "checkpoints_timed", "checkpoint_write_ms", "checkpoint_sync_ms"} {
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

// postgresDifference computes measured activity without subtracting estimated row counts as counters.
func postgresDifference(before, after *postgresSnapshot) (*PostgresDiagnostics, error) {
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
	report := &PostgresDiagnostics{
		Settings: after.Settings,
		Counters: counters,
		Tables:   make(map[string]PostgresTableDiagnostics, len(after.Tables)),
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
		report.Tables[name] = PostgresTableDiagnostics{Counters: deltas, Before: first, After: last}
	}
	return report, nil
}

// print writes measured PostgreSQL statistics and a concise per-table activity summary.
func (p PostgresDiagnostics) print(output io.Writer) {
	_, _ = fmt.Fprintln(output, "\nPostgreSQL settings:")
	for _, key := range slices.Sorted(maps.Keys(p.Settings)) {
		fmt.Fprintf(output, "  %s: %s\n", key, p.Settings[key])
	}
	_, _ = fmt.Fprintln(output, "PostgreSQL statistics deltas (asynchronously published):")
	for _, key := range slices.Sorted(maps.Keys(p.Counters)) {
		fmt.Fprintf(output, "  %s: %.3f\n", key, p.Counters[key])
	}
	printAverage(output, p.Counters, "WAL full-page image bytes (%)", "wal_fpi_bytes", "wal_bytes", 100)
	_, _ = fmt.Fprintln(output, "PostgreSQL table activity (row estimates and allocation at boundaries):")
	for _, name := range slices.Sorted(maps.Keys(p.Tables)) {
		table := p.Tables[name]
		fmt.Fprintf(output, "  %s: inserts %.0f, updates %.0f, deletes %.0f, autovacuums %.0f, live %d -> %d, dead %d -> %d, table/index growth %d/%d bytes\n", name, table.Counters["n_tup_ins"], table.Counters["n_tup_upd"], table.Counters["n_tup_del"], table.Counters["autovacuum_count"], table.Before.LiveTuples, table.After.LiveTuples, table.Before.DeadTuples, table.After.DeadTuples, table.After.TableBytes-table.Before.TableBytes, table.After.IndexBytes-table.Before.IndexBytes)
		printAverage(output, table.Counters, "    HOT updates (%)", "n_tup_hot_upd", "n_tup_upd", 100)
	}
}

// comparePostgres compares available PostgreSQL diagnostics and exposes intentional configuration changes.
func comparePostgres(output io.Writer, baseline, candidate Report) {
	if baseline.Postgres == nil || candidate.Postgres == nil {
		_, _ = fmt.Fprintln(output, "PostgreSQL statistics comparison unavailable: collect both reports with WAL diagnostics.")
		return
	}
	first, last := baseline.Postgres, candidate.Postgres
	for _, key := range slices.Sorted(maps.Keys(first.Settings)) {
		if value, ok := last.Settings[key]; !ok || value != first.Settings[key] {
			fmt.Fprintf(output, "PostgreSQL setting %s: %s -> %s\n", key, first.Settings[key], value)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(first.Counters)) {
		if value, ok := last.Counters[key]; ok {
			compareValue(output, "postgres "+key+" /s", first.Counters[key]/baseline.ElapsedSeconds, value/candidate.ElapsedSeconds)
		}
	}
	comparePostgresRatio(output, "WAL full-page image bytes (%)", first.Counters, last.Counters, "wal_fpi_bytes", "wal_bytes")
	for _, key := range []string{"wal_fpi", "wal_records", "wal_fpi_bytes"} {
		if value, ok := first.Counters[key]; ok {
			if next, exists := last.Counters[key]; exists {
				compareValue(output, "postgres "+key+" /ping", value/float64(baseline.Successful), next/float64(candidate.Successful))
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(first.Tables)) {
		initial := first.Tables[name]
		final, ok := last.Tables[name]
		if !ok {
			continue
		}
		comparePostgresRatio(output, name+" HOT updates (%)", initial.Counters, final.Counters, "n_tup_hot_upd", "n_tup_upd")
		compareValue(output, name+" index growth bytes/ping", float64(initial.After.IndexBytes-initial.Before.IndexBytes)/float64(baseline.Successful), float64(final.After.IndexBytes-final.Before.IndexBytes)/float64(candidate.Successful))
		compareValue(output, name+" dead tuples (end estimate)", float64(initial.After.DeadTuples), float64(final.After.DeadTuples))
		compareValue(output, name+" autovacuums /s", initial.Counters["autovacuum_count"]/baseline.ElapsedSeconds, final.Counters["autovacuum_count"]/candidate.ElapsedSeconds)
	}
}

// comparePostgresRatio compares ratios only if both reports contain nonzero denominators.
func comparePostgresRatio(output io.Writer, label string, before, after map[string]float64, numerator, denominator string) {
	first, ok := counterRatio(before, numerator, denominator)
	last, exists := counterRatio(after, numerator, denominator)
	if ok && exists {
		compareValue(output, label, first*100, last*100)
	}
}
