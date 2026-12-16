package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/containeroo/echo/test/internal/docker"
)

// sqlFile streams the benchmark-specific bulk SQL into the disposable database.
func (h harness) sqlFile(ctx context.Context, name string, output io.Writer, args ...string) error {
	file, err := os.Open(filepath.Join("test/benchmark/sql", name))
	if err != nil {
		return err
	}
	defer file.Close() // nolint:errcheck

	return docker.SQL(ctx, h.postgres, "postgres", "postgres", file, output, args...)
}

// query executes a fixture query without connecting the caller's stdin.
func (h harness) query(ctx context.Context, query string) error {
	return docker.SQL(ctx, h.postgres, "postgres", "postgres", nil, os.Stdout, "-c", query)
}

// seed prepares indexed history in chronological order and verifies the UUID population.
func (h harness) seed(ctx context.Context) error {
	if h.eventIndex == "brin" {
		fmt.Println("Testing BRIN instead of the global event age B-tree")

		if err := h.sqlFile(ctx, "event-age-brin.sql", os.Stdout); err != nil {
			return err
		}
	}

	if err := h.seedSignals(ctx); err != nil {
		return err
	}

	if err := h.seedHistory(ctx, h.expiredHistory, 31); err != nil {
		return err
	}

	if err := h.seedHistory(ctx, h.history, 0); err != nil {
		return err
	}

	if h.eventIndex == "brin" {
		if err := h.query(ctx, "SELECT brin_summarize_new_values('signal_events_retention_brin'::regclass)"); err != nil {
			return err
		}
	}

	if err := h.query(ctx, "ANALYZE signals; ANALYZE signal_state; ANALYZE signal_events; ANALYZE signal_runs;"); err != nil {
		return err
	}

	if h.outage > 0 {
		fmt.Printf("Seeding %d additional waiting outage signals\n", h.outage)
		return h.sqlFile(ctx, "seed-outage-signals.sql", os.Stdout, "-At", "-v", "signals="+strconv.Itoa(h.outage))
	}

	return nil
}

// seedSignals streams the seeded IDs to disk and validates their count before measurement.
func (h harness) seedSignals(ctx context.Context) error {
	fmt.Printf("Seeding %d signals (database pool: %d, PostgreSQL: %s)\n", h.signals, h.connections, h.postgresImage)
	path := filepath.Join(h.workdir, "ids")

	file, err := os.Create(path)
	if err != nil {
		return err
	}

	err = h.sqlFile(ctx, "seed-signals.sql", file, "-At", "-v", "signals="+strconv.Itoa(h.signals))

	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}

	input, err := os.Open(path)
	if err != nil {
		return err
	}
	defer input.Close() // nolint:errcheck

	scan := bufio.NewScanner(input)
	count := 0

	for scan.Scan() {
		count++
	}

	if err := scan.Err(); err != nil {
		return err
	}

	if count != h.signals {
		return errors.New("seed returned an unexpected number of signal IDs")
	}

	return nil
}

// seedHistory inserts an optional ordinary ping population using its explicit age.
func (h harness) seedHistory(ctx context.Context, count, age int) error {
	if count == 0 {
		return nil
	}

	fmt.Printf("Seeding %d ordinary ping events per signal (%d days old)\n", count, age)

	return h.sqlFile(ctx, "seed-history.sql", os.Stdout,
		"-v", "history_per_signal="+strconv.Itoa(count),
		"-v", "history_age_days="+strconv.Itoa(age),
	)
}
