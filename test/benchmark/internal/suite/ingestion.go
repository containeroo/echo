// Package suite runs ingestion configurations against one shared workload.
package suite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/report"
)

// MaxRepeats keeps six profiles within the harness limit of one million rounds.
const MaxRepeats = 1_000_000 / 6

// profiles returns the six settings in baseline-first order.
func profiles(queue int) []report.IngestionSettings {
	return []report.IngestionSettings{
		{Size: 64, Delay: 2 * time.Millisecond, Workers: 2, QueueSize: queue},
		{Size: 64, Delay: 5 * time.Millisecond, Workers: 2, QueueSize: queue},
		{Size: 128, Delay: 2 * time.Millisecond, Workers: 2, QueueSize: queue},
		{Size: 128, Delay: 5 * time.Millisecond, Workers: 2, QueueSize: queue},
		{Size: 128, Delay: 10 * time.Millisecond, Workers: 2, QueueSize: queue},
		{Size: 128, Delay: 5 * time.Millisecond, Workers: 1, QueueSize: queue},
	}
}

// Fixture runs one isolated measurement with the selected settings.
type Fixture func(context.Context, config.Harness) error

// Run uses a fresh directory to prevent old JSON files from masking failed rounds.
func Run(ctx context.Context, out io.Writer, base config.Harness, repeats int, run Fixture) error {
	settings := profiles(base.QueueSize)
	if repeats < 1 || repeats > MaxRepeats {
		return errors.New("BENCH_REPEATS must be positive and fit within one million rounds")
	}
	if base.QueueSize < 128 {
		return errors.New("ingestion requires BENCH_INGESTION_QUEUE_SIZE >= 128")
	}

	if err := os.MkdirAll(base.Results, 0o755); err != nil {
		return err
	}

	dir, err := os.MkdirTemp(base.Results, "ingestion-")
	if err != nil {
		return err
	}

	base.Results = dir
	if _, err := fmt.Fprintf(out, "Suite results: %s\n", dir); err != nil {
		return err
	}

	names := roundNames(settings, repeats)
	if err := os.WriteFile(filepath.Join(dir, "rounds.txt"), []byte(strings.Join(names, "\n")), 0o644); err != nil {
		return err
	}

	results := newComparison(out)
	for i, name := range names {
		p := settings[i%len(settings)]

		round := base
		round.BatchSize = p.Size
		round.BatchDelay = p.Delay
		round.Workers = p.Workers
		round.Round = fmt.Sprintf("%d/%d", i+1, len(names))
		round.Output = name

		if err := run(ctx, round); err != nil {
			results.fail(name, err)
			break
		}

		if err := results.add(filepath.Join(dir, name), &p); err != nil {
			results.fail(name, err)
			break
		}
	}

	return results.print()
}

// roundNames interleaves profiles across repeats and preserves planned order for replay.
func roundNames(settings []report.IngestionSettings, repeats int) []string {
	names := make([]string, 0, len(settings)*repeats)
	for range repeats {
		for _, p := range settings {
			names = append(names, fmt.Sprintf("%06d-%d-%s-%dw.json", len(names)+1, p.Size, p.Delay, p.Workers))
		}
	}

	return names
}
