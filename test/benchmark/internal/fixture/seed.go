// Package fixture prepares high-volume SQL benchmark data.
package fixture

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/internal/docker"
)

// seeder owns the connection coordinates for the disposable database fixture.
type seeder struct {
	// settings defines the benchmark fixture configuration.
	settings config.Harness
	// postgres identifies the disposable database container.
	postgres string
	// workDir contains the generated signal IDs.
	workDir string
}

// Seed populates the disposable database and writes the signal IDs used by the runner.
func Seed(ctx context.Context, settings config.Harness, postgres, workdir string) error {
	h := seeder{
		settings: settings,
		postgres: postgres,
		workDir:  workdir,
	}

	return h.seed(ctx)
}

// sqlFile streams the benchmark-specific bulk SQL into the disposable database.
func (h seeder) sqlFile(ctx context.Context, name string, output io.Writer, args ...string) error {
	file, err := os.Open(filepath.Join("test/benchmark/sql", name))
	if err != nil {
		return err
	}
	defer file.Close() // nolint:errcheck

	return docker.SQL(ctx, h.postgres, "postgres", "postgres", file, output, args...)
}

// query executes a fixture query without connecting the caller's stdin.
func (h seeder) query(ctx context.Context, query string) error {
	output := io.Writer(io.Discard)

	if config.EffectiveReport(h.settings.Report, h.settings.Summary) == config.ReportDebug {
		output = os.Stdout
	}

	return docker.SQL(ctx, h.postgres, "postgres", "postgres", nil, output, "-c", query)
}

// seed prepares indexed history in the requested order and verifies the UUID population.
func (h seeder) seed(ctx context.Context) error {
	if h.settings.EventIndex == config.EventIndexBTree {
		fmt.Println("Testing the legacy global event age B-tree")

		if err := h.sqlFile(ctx, "event-age-btree.sql", os.Stdout); err != nil {
			return err
		}
	}

	if err := h.seedSignals(ctx); err != nil {
		return err
	}

	if err := h.seedEventHistory(ctx); err != nil {
		return err
	}

	if h.settings.EventIndex == config.EventIndexBRIN {
		if err := h.query(ctx, "SELECT brin_summarize_new_values('signal_events_retention_brin'::regclass)"); err != nil {
			return err
		}
	}

	if err := h.query(ctx, `
ANALYZE signals;
ANALYZE signal_state;
ANALYZE signal_events;
ANALYZE signal_runs;
`); err != nil {
		return err
	}

	if h.settings.Outage > 0 {
		fmt.Printf("Seeding %d additional waiting outage signals\n", h.settings.Outage)
		return h.sqlFile(ctx, "seed-outage-signals.sql", os.Stdout, "-At", "-v", "signals="+strconv.Itoa(h.settings.Outage))
	}

	return nil
}

// seedSignals streams the seeded IDs to disk and validates their count before measurement.
func (h seeder) seedSignals(ctx context.Context) error {
	fmt.Printf("Seeding %d signals (database pool: %d, PostgreSQL: %s)\n", h.settings.Signals, h.settings.Connections, h.settings.PostgresImage)
	path := filepath.Join(h.workDir, "ids")

	file, err := os.Create(path)
	if err != nil {
		return err
	}

	err = h.sqlFile(ctx, "seed-signals.sql", file, "-At", "-v", "signals="+strconv.Itoa(h.settings.Signals))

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

	if count != h.settings.Signals {
		return errors.New("seed returned an unexpected number of signal IDs")
	}

	return nil
}

// seedEventHistory preserves the same per-signal populations in both layouts.
func (h seeder) seedEventHistory(ctx context.Context) error {
	if h.settings.ExpiredHistory == 0 {
		return h.sqlFile(ctx, "seed-ring-pings.sql", os.Stdout,
			"-v", "capacity="+strconv.Itoa(h.settings.PingLimit),
			"-v", "history_per_signal="+strconv.Itoa(h.settings.History))
	}
	if h.settings.ScatterHistory {
		fmt.Printf("Interleaving %d expired and %d recent pings per signal\n", h.settings.ExpiredHistory, h.settings.History)
		return h.sqlFile(ctx, "seed-scattered-history.sql", os.Stdout,
			"-v", "expired="+strconv.Itoa(h.settings.ExpiredHistory),
			"-v", "total="+strconv.Itoa(h.settings.History+h.settings.ExpiredHistory),
		)
	}

	if err := h.seedHistory(ctx, h.settings.ExpiredHistory, 31); err != nil {
		return err
	}
	return h.seedHistory(ctx, h.settings.History, 0)
}

// seedHistory inserts an optional ordinary ping population using its explicit age.
func (h seeder) seedHistory(ctx context.Context, count, age int) error {
	if count == 0 {
		return nil
	}

	fmt.Printf("Seeding %d ordinary ping events per signal (%d days old)\n", count, age)

	return h.sqlFile(ctx, "seed-history.sql", os.Stdout,
		"-v", "history_per_signal="+strconv.Itoa(count),
		"-v", "history_age_days="+strconv.Itoa(age),
	)
}
