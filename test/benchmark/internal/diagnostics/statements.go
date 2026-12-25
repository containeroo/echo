// Package diagnostics collects opt-in measurements from disposable benchmark containers.
package diagnostics

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/containeroo/echo/test/benchmark/internal/report"
	"github.com/containeroo/echo/test/internal/docker"
)

// statementLimit bounds the SQL text retained in a benchmark report.
const statementLimit = 20

// statementsSQL captures all statement counters before ranking deltas; no statistics are reset.
const statementsSQL = `
SELECT jsonb_build_object(
    'reset', i.stats_reset,
    'dealloc', i.dealloc,
    'statements', coalesce((
        SELECT jsonb_object_agg(userid::text || ':' || queryid::text, jsonb_build_object(
            'query', query,
            'query_id', queryid::text,
            'calls', calls,
            'execution_ms', total_exec_time,
            'rows', rows,
            'shared_reads', shared_blks_read,
            'shared_hits', shared_blks_hit,
            'wal_bytes', wal_bytes
        ))
        FROM pg_stat_statements
        WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())
          AND toplevel AND queryid IS NOT NULL
    ), '{}'::jsonb)
)
FROM pg_stat_statements_info i`

// statementSnapshot holds cumulative statement statistics and their reset/eviction markers.
type statementSnapshot struct {
	// Reset identifies the statistics reset boundary.
	Reset string `json:"reset"`
	// Dealloc counts statement entry evictions.
	Dealloc int64 `json:"dealloc"`
	// Statements maps statement identities to cumulative counters.
	Statements map[string]report.StatementCost `json:"statements"`
}

// query runs diagnostic SQL without contributing statement statistics of its own.
func query(ctx context.Context, container, sql string) ([]byte, error) {
	args := []string{
		"exec", container,
		"psql",
		"-X",
		"-qAt",
		"-v",
		"ON_ERROR_STOP=1",
		"-U", "postgres",
		"-d", "postgres",
		"-c", "SET pg_stat_statements.track = 'none'",
		"-c", sql,
	}
	return docker.Output(ctx, args...)
}

// readStatements captures the current statement statistics from the disposable database.
func readStatements(ctx context.Context, container string) (statementSnapshot, error) {
	var snapshot statementSnapshot

	output, err := query(ctx, container, statementsSQL)
	if err != nil {
		return snapshot, fmt.Errorf("extended diagnostics require preloaded pg_stat_statements and its extension: %w", err)
	}

	if err := json.Unmarshal(output, &snapshot); err != nil {
		return snapshot, fmt.Errorf("decode statement statistics: %w", err)
	}

	if snapshot.Statements == nil || snapshot.Reset == "" {
		return snapshot, errors.New("incomplete statement snapshot")
	}

	return snapshot, nil
}

// statementDifference ranks measured statement deltas and rejects detectable resets or evictions.
func statementDifference(before, after statementSnapshot) ([]report.StatementCost, error) {
	if before.Reset != after.Reset || before.Dealloc != after.Dealloc {
		return nil, errors.New("statement statistics reset or evicted during benchmark")
	}

	for key := range before.Statements {
		if _, exists := after.Statements[key]; !exists {
			return nil, errors.New("statement disappeared during benchmark")
		}
	}

	result := make([]report.StatementCost, 0, len(after.Statements))
	for key, last := range after.Statements {
		delta, err := statementDelta(before.Statements[key], last)
		if err != nil {
			return nil, err
		}

		if delta.Calls > 0 {
			result = append(result, delta)
		}
	}

	slices.SortFunc(result, compareStatements)

	return result, nil
}

// statementDelta subtracts cumulative counters without treating reset entries as measurements.
func statementDelta(first, last report.StatementCost) (report.StatementCost, error) {
	last.Calls -= first.Calls
	last.ExecutionMillis -= first.ExecutionMillis
	last.Rows -= first.Rows
	last.SharedReads -= first.SharedReads
	last.SharedHits -= first.SharedHits
	last.WALBytes -= first.WALBytes

	if last.Calls < 0 || last.ExecutionMillis < 0 || last.Rows < 0 || last.SharedReads < 0 || last.SharedHits < 0 || last.WALBytes < 0 {
		return report.StatementCost{}, errors.New("statement counter decreased during benchmark")
	}

	return last, nil
}

// compareStatements sorts expensive statements first, with deterministic ties.
func compareStatements(a, b report.StatementCost) int {
	if order := cmp.Compare(b.ExecutionMillis, a.ExecutionMillis); order != 0 {
		return order
	}

	if order := cmp.Compare(b.Calls, a.Calls); order != 0 {
		return order
	}

	return cmp.Compare(a.Query, b.Query)
}
