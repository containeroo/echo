package compare

import (
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// comparePostgres compares available PostgreSQL diagnostics and exposes intentional configuration changes.
func comparePostgres(output io.Writer, baseline, candidate benchreport.Report) {
	if baseline.Postgres == nil || candidate.Postgres == nil {
		_, _ = fmt.Fprintln(output, "PostgreSQL statistics comparison unavailable: collect both reports with WAL diagnostics.")
		return
	}
	first, last := baseline.Postgres, candidate.Postgres
	for _, key := range slices.Sorted(maps.Keys(first.Settings)) {
		if value, ok := last.Settings[key]; !ok || value != first.Settings[key] {
			_, _ = fmt.Fprintf(output, "PostgreSQL setting %s: %s -> %s\n", key, first.Settings[key], value)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(first.Counters)) {
		if value, ok := last.Counters[key]; ok {
			compareValue(
				output,
				"postgres "+key+" /s",
				first.Counters[key]/baseline.ElapsedSeconds,
				value/candidate.ElapsedSeconds,
			)
		}
	}
	comparePostgresRatio(output, metrics.WALFullPageImages.Label, first.Counters, last.Counters, metrics.WALFullPageImages)
	compareWALPerPing(output, baseline, candidate)
	for _, name := range slices.Sorted(maps.Keys(first.Tables)) {
		initial := first.Tables[name]
		final, ok := last.Tables[name]
		if !ok {
			continue
		}
		comparePostgresRatio(output, name+" "+metrics.HOTUpdates.Label, initial.Counters, final.Counters, metrics.HOTUpdates)
		baselineGrowth := initial.After.IndexBytes - initial.Before.IndexBytes
		candidateGrowth := final.After.IndexBytes - final.Before.IndexBytes
		compareValue(
			output,
			name+" index growth bytes/ping",
			float64(baselineGrowth)/float64(baseline.Successful),
			float64(candidateGrowth)/float64(candidate.Successful),
		)
		compareValue(
			output,
			name+" dead tuples (end estimate)",
			float64(initial.After.DeadTuples),
			float64(final.After.DeadTuples),
		)
		compareValue(
			output,
			name+" autovacuums /s",
			initial.Counters["autovacuum_count"]/baseline.ElapsedSeconds,
			final.Counters["autovacuum_count"]/candidate.ElapsedSeconds,
		)
	}
}

// comparePostgresRatio compares ratios only if both reports contain nonzero denominators.
func comparePostgresRatio(output io.Writer, label string, before, after map[string]float64, ratio metrics.Derived) {
	first, ok := ratio.Value(before)
	last, exists := ratio.Value(after)
	if ok && exists {
		compareValue(output, label, first, last)
	}
}

// compareWALPerPing normalizes shared WAL counters by each run's acknowledged pings.
func compareWALPerPing(output io.Writer, baseline, candidate benchreport.Report) {
	for _, key := range []string{"wal_fpi", "wal_records", "wal_fpi_bytes"} {
		before, hasBefore := baseline.Postgres.Counters[key]
		after, hasAfter := candidate.Postgres.Counters[key]
		if hasBefore && hasAfter {
			compareValue(
				output,
				"postgres "+key+" /ping",
				before/float64(baseline.Successful),
				after/float64(candidate.Successful),
			)
		}
	}
}
