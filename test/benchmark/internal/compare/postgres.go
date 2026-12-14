package compare

import (
	"maps"
	"slices"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// comparePostgres compares available PostgreSQL diagnostics and exposes intentional configuration changes.
func (c *comparison) comparePostgres(baseline, candidate benchreport.Report) {
	if baseline.Postgres == nil || candidate.Postgres == nil {
		c.output.Println("PostgreSQL statistics comparison unavailable: collect both reports with WAL diagnostics.")
		return
	}
	first, last := baseline.Postgres, candidate.Postgres
	for _, key := range slices.Sorted(maps.Keys(first.Settings)) {
		if value, ok := last.Settings[key]; !ok || value != first.Settings[key] {
			c.output.Printf("PostgreSQL setting %s: %s -> %s\n", key, first.Settings[key], value)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(first.Counters)) {
		if value, ok := last.Counters[key]; ok {
			c.compareValue(
				"postgres "+key+" /s",
				first.Counters[key]/baseline.ElapsedSeconds,
				value/candidate.ElapsedSeconds,
			)
		}
	}
	c.comparePostgresRatio(metrics.WALFullPageImages.Label, first.Counters, last.Counters, metrics.WALFullPageImages)
	c.compareWALPerPing(baseline, candidate)
	c.compareWALTimings(first.Counters, last.Counters)
	c.compareSignalStorage(baseline, candidate)
	c.compareScheduleIndex(baseline, candidate)
	c.compareEventIndexStorage(baseline, candidate)
	for _, name := range slices.Sorted(maps.Keys(first.Tables)) {
		initial := first.Tables[name]
		final, ok := last.Tables[name]
		if !ok {
			continue
		}
		c.comparePostgresRatio(name+" "+metrics.HOTUpdates.Label, initial.Counters, final.Counters, metrics.HOTUpdates)
		c.comparePostgresRatio(name+" "+metrics.NewPageUpdates.Label, initial.Counters, final.Counters, metrics.NewPageUpdates)
		baselineGrowth := initial.After.IndexBytes - initial.Before.IndexBytes
		candidateGrowth := final.After.IndexBytes - final.Before.IndexBytes
		c.compareValue(
			name+" index growth bytes/ping",
			float64(baselineGrowth)/float64(baseline.Successful),
			float64(candidateGrowth)/float64(candidate.Successful),
		)
		c.compareValue(
			name+" dead tuples (end estimate)",
			float64(initial.After.DeadTuples),
			float64(final.After.DeadTuples),
		)
		c.compareValue(
			name+" autovacuums /s",
			initial.Counters["autovacuum_count"]/baseline.ElapsedSeconds,
			final.Counters["autovacuum_count"]/candidate.ElapsedSeconds,
		)
	}
}

// comparePostgresRatio compares ratios only if both reports contain nonzero denominators.
func (c *comparison) comparePostgresRatio(label string, before, after map[string]float64, ratio metrics.Derived) {
	first, ok := ratio.Value(before)
	last, exists := ratio.Value(after)
	if ok && exists {
		c.compareValue(label, first, last)
	}
}

// compareWALPerPing normalizes shared WAL counters by each run's acknowledged pings.
func (c *comparison) compareWALPerPing(baseline, candidate benchreport.Report) {
	for _, key := range []string{"wal_fpi", "wal_records", "wal_fpi_bytes"} {
		before, hasBefore := baseline.Postgres.Counters[key]
		after, hasAfter := candidate.Postgres.Counters[key]
		if hasBefore && hasAfter {
			c.compareValue(
				"postgres "+key+" /ping",
				before/float64(baseline.Successful),
				after/float64(candidate.Successful),
			)
		}
	}
}

// signalStorage contains the combined allocation and activity of configuration and runtime state.
type signalStorage struct {
	// indexGrowth is the change in allocated index bytes across both relations.
	indexGrowth int64
	// totalGrowth is the change in total allocated bytes across both relations.
	totalGrowth int64
	// deadTuples estimates the number of dead tuples at the end of measurement.
	deadTuples int64
	// configurationUpdates counts new configuration row versions.
	configurationUpdates float64
	// runtimeUpdates counts new runtime row versions.
	runtimeUpdates float64
}

// signalStorageTotals combines signal relations so a schema split cannot hide write amplification.
func signalStorageTotals(tables map[string]benchreport.PostgresTableDiagnostics) (signalStorage, bool) {
	configuration, ok := tables["public.signals"]
	if !ok {
		return signalStorage{}, false
	}
	state := tables["public.signal_state"]
	return signalStorage{
		indexGrowth:          configuration.After.IndexBytes - configuration.Before.IndexBytes + state.After.IndexBytes - state.Before.IndexBytes,
		totalGrowth:          configuration.After.TotalBytes - configuration.Before.TotalBytes + state.After.TotalBytes - state.Before.TotalBytes,
		deadTuples:           configuration.After.DeadTuples + state.After.DeadTuples,
		configurationUpdates: configuration.Counters["n_tup_upd"],
		runtimeUpdates:       state.Counters["n_tup_upd"],
	}, true
}

// compareSignalStorage compares the complete signal storage footprint across schema layouts.
func (c *comparison) compareSignalStorage(baseline, candidate benchreport.Report) {
	first, ok := signalStorageTotals(baseline.Postgres.Tables)
	last, exists := signalStorageTotals(candidate.Postgres.Tables)
	if !ok || !exists || baseline.Successful == 0 || candidate.Successful == 0 {
		return
	}
	_, hadState := baseline.Postgres.Tables["public.signal_state"]
	_, hasState := candidate.Postgres.Tables["public.signal_state"]
	if !hadState && !hasState {
		return
	}
	if hadState != hasState {
		c.output.Println("Signal storage layouts differ: compare the combined configuration and runtime relations.")
	}
	before, after := float64(baseline.Successful), float64(candidate.Successful)
	c.compareValue("signal storage index growth bytes/ping", float64(first.indexGrowth)/before, float64(last.indexGrowth)/after)
	c.compareValue("signal storage total growth bytes/ping", float64(first.totalGrowth)/before, float64(last.totalGrowth)/after)
	c.compareValue("signal storage dead tuples (end estimate)", float64(first.deadTuples), float64(last.deadTuples))
	c.compareValue("signals updates/ping (configuration or combined)", first.configurationUpdates/before, last.configurationUpdates/after)
	// A missing table is not a zero-valued measurement; print new state separately.
	if hadState && hasState {
		c.compareValue("signal_state updates/ping", first.runtimeUpdates/before, last.runtimeUpdates/after)
		return
	}
	if hasState {
		c.output.Printf("%-58s %14s %14.3f %12s\n", "signal_state updates/ping", "n/a", last.runtimeUpdates/after, "n/a")
	}
}

// scheduleIndexGrowth measures the allocated growth of the active runtime schedule index.
func scheduleIndexGrowth(tables map[string]benchreport.PostgresTableDiagnostics) (int64, bool) {
	state, ok := tables["public.signal_state"]
	if !ok {
		return 0, false
	}
	for _, name := range []string{"signal_state_next_check", "signal_state_schedule_deadline"} {
		before, hadIndex := state.Before.Indexes[name]
		after, hasIndex := state.After.Indexes[name]
		if hadIndex && hasIndex {
			return after - before, true
		}
	}
	return 0, false
}

// compareScheduleIndex reports scheduler index growth across exact and conservative check layouts.
func (c *comparison) compareScheduleIndex(baseline, candidate benchreport.Report) {
	before, ok := scheduleIndexGrowth(baseline.Postgres.Tables)
	after, exists := scheduleIndexGrowth(candidate.Postgres.Tables)
	if !ok || !exists || baseline.Successful == 0 || candidate.Successful == 0 {
		return
	}
	c.compareValue("schedule index growth bytes/ping", float64(before)/float64(baseline.Successful), float64(after)/float64(candidate.Successful))
}
