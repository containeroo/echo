// Package postgres collects database statistics and committed fixture counts.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
	"github.com/containeroo/echo/test/internal/docker"
)

// StorageSnapshot reads absolute allocation and WAL position from PostgreSQL in one statement.
func StorageSnapshot(ctx context.Context, container string) (benchreport.StorageGrowth, error) {
	output, err := docker.Output(
		ctx,
		"exec", container,
		"psql",
		"-X",
		"-qAt",
		"-F", " ",
		"-v", "ON_ERROR_STOP=1",
		"-U", "postgres",
		"-d", "postgres",
		"-c", `
SELECT pg_database_size(current_database()),
       pg_wal_lsn_diff(pg_current_wal_insert_lsn(), '0/0')::bigint
`,
	)
	if err != nil {
		return benchreport.StorageGrowth{}, err
	}

	var snapshot benchreport.StorageGrowth

	if _, err := fmt.Sscan(string(output), &snapshot.DatabaseBytes, &snapshot.WALBytes); err != nil {
		return benchreport.StorageGrowth{}, fmt.Errorf("decode storage snapshot: %w", err)
	}

	return snapshot, nil
}

// StorageDifference calculates growth and rejects a decreasing WAL insertion position.
func StorageDifference(before, after benchreport.StorageGrowth) (benchreport.StorageGrowth, error) {
	if after.WALBytes < before.WALBytes {
		return benchreport.StorageGrowth{}, errors.New("unexpected decrease in WAL position during benchmark")
	}
	return benchreport.StorageGrowth{
		DatabaseBytes: after.DatabaseBytes - before.DatabaseBytes,
		WALBytes:      after.WALBytes - before.WALBytes,
	}, nil
}

// Query executes fixture SQL with the caller’s deadline and includes psql diagnostics on failure.
func Query(ctx context.Context, container, query string) ([]byte, error) {
	output, err := exec.CommandContext(
		ctx,
		"docker",
		"exec",
		container,
		"psql",
		"-X",
		"-qAt",
		"-F", " ",
		"-v", "ON_ERROR_STOP=1",
		"-U", "postgres",
		"-d", "postgres",
		"-c", query,
	).Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("benchmark SQL: %w", ctx.Err())
		}

		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return nil, fmt.Errorf("benchmark SQL: %w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("benchmark SQL: %w", err)
	}

	return output, nil
}

// PingHistorySnapshot reads retained and pruned ping counts from one MVCC snapshot.
func PingHistorySnapshot(ctx context.Context, db config.Database) (benchreport.PingHistoryCounts, error) {
	container := db.Container
	if db.PingHistoryLimit > 0 {
		return ringSnapshot(ctx, db)
	}
	if db.ExpiredHistoryPerSignal > 0 {
		return expiredPingHistorySnapshot(ctx, container)
	}

	raw, err := Query(ctx, container, `
SELECT (SELECT coalesce(sum(cardinality(timestamps)),0) FROM signal_pings) + (SELECT count(*) FROM signal_events WHERE kind = 'ping'), pruned_ping_events
FROM maintenance_status WHERE singleton
`)
	if err != nil {
		return benchreport.PingHistoryCounts{}, err
	}

	var counts benchreport.PingHistoryCounts

	if _, err := fmt.Sscan(string(raw), &counts.Retained, &counts.Pruned); err != nil {
		return benchreport.PingHistoryCounts{}, fmt.Errorf("decode ping history snapshot: %w", err)
	}

	return counts, nil
}

// expiredPingHistorySnapshot measures age-retention progress with consistent exact counts.
func expiredPingHistorySnapshot(ctx context.Context, container string) (benchreport.PingHistoryCounts, error) {
	raw, err := Query(ctx, container, `
SELECT h.retained + (SELECT coalesce(sum(cardinality(timestamps)),0) FROM signal_pings), m.pruned_ping_events, h.expired
FROM maintenance_status m
CROSS JOIN (
    SELECT count(*) AS retained,
           count(*) FILTER (WHERE occurred_at < now() - interval '720 hours') AS expired
    FROM signal_events WHERE kind = 'ping'
) h
WHERE m.singleton
`)
	if err != nil {
		return benchreport.PingHistoryCounts{}, err
	}

	var counts benchreport.PingHistoryCounts
	var expired int64

	if _, err := fmt.Sscan(string(raw), &counts.Retained, &counts.Pruned, &expired); err != nil {
		return benchreport.PingHistoryCounts{}, fmt.Errorf("decode expired ping history snapshot: %w", err)
	}

	counts.Expired = &expired
	return counts, nil
}
