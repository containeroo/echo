package compare

import (
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// compareEventAgeIndex labels intentional index layout changes without changing workload compatibility.
func (c *comparison) compareEventAgeIndex(baseline, candidate benchreport.Workload) {
	if baseline.ScatterHistory != candidate.ScatterHistory {
		c.output.Printf("Warning: scattered history differs between runs (%t vs %t).\n", baseline.ScatterHistory, candidate.ScatterHistory)
	}
	if baseline.EventAgeIndex == candidate.EventAgeIndex {
		return
	}
	c.output.Printf("Event age index layouts: %s vs %s (empty means unspecified).\n", baseline.EventAgeIndex, candidate.EventAgeIndex)
}

// compareExpiredHistory reports exact backlog progress, including unsuccessful drains.
func (c *comparison) compareExpiredHistory(baseline, candidate benchreport.Report) {
	if baseline.PingHistory == nil || candidate.PingHistory == nil {
		return
	}
	first, last := baseline.PingHistory, candidate.PingHistory
	if baseline.Workload.PingHistoryLimit > 0 && candidate.Workload.PingHistoryLimit > 0 {
		c.compareValue("Retained pings at end", float64(first.After.Retained), float64(last.After.Retained))
		c.compareValue("Pings pruned during measurement", float64(first.After.Pruned-first.Before.Pruned), float64(last.After.Pruned-last.Before.Pruned))
	}
	if first.After.Overwritten > 0 || last.After.Overwritten > 0 {
		c.compareValue("Pings overwritten during measurement", float64(first.After.Overwritten-first.Before.Overwritten), float64(last.After.Overwritten-last.Before.Overwritten))
	}
	if first.After.Excess != nil && last.After.Excess != nil {
		c.compareValue("Pings above signal limits", float64(*first.After.Excess), float64(*last.After.Excess))
	}
	if first.Before.Expired == nil || first.After.Expired == nil || last.Before.Expired == nil || last.After.Expired == nil {
		return
	}
	c.compareValue("Expired pings remaining", float64(*first.After.Expired), float64(*last.After.Expired))
	c.compareValue("Expired pings pruned", float64(*first.Before.Expired-*first.After.Expired), float64(*last.Before.Expired-*last.After.Expired))
}

// eventAgeIndexSize locates the global timestamp index in either fixture layout.
func eventAgeIndexSize(snapshot benchreport.TableSnapshot) (int64, bool) {
	for _, name := range []string{"signal_events_retention", "signal_events_retention_brin"} {
		if size, ok := snapshot.Indexes[name]; ok {
			return size, true
		}
	}
	return 0, false
}

// compareEventIndexStorage compares age and per-signal history index allocation independently.
func (c *comparison) compareEventIndexStorage(baseline, candidate benchreport.Report) {
	first, ok := baseline.Postgres.Tables["public.signal_events"]
	last, exists := candidate.Postgres.Tables["public.signal_events"]
	if !ok || !exists {
		return
	}
	// The compact fixture keeps lifecycle events in the original relation.
	firstPings, splitFirst := baseline.Postgres.Tables["public.signal_pings"]
	lastPings, splitLast := candidate.Postgres.Tables["public.signal_pings"]
	c.compareValue("Combined history storage at end (bytes)",
		float64(first.After.TotalBytes+firstPings.After.TotalBytes),
		float64(last.After.TotalBytes+lastPings.After.TotalBytes))
	if splitFirst || splitLast {
		return
	}
	c.comparePerSignalHistoryIndex(baseline, candidate, first, last)
	beforeStart, hadStart := eventAgeIndexSize(first.Before)
	beforeEnd, hadEnd := eventAgeIndexSize(first.After)
	afterStart, hasStart := eventAgeIndexSize(last.Before)
	afterEnd, hasEnd := eventAgeIndexSize(last.After)
	if !hadStart || !hadEnd || !hasStart || !hasEnd {
		return
	}
	c.compareValue("Event age index end bytes", float64(beforeEnd), float64(afterEnd))
	c.compareValue("Event age index growth bytes/ping", float64(beforeEnd-beforeStart)/float64(baseline.Successful), float64(afterEnd-afterStart)/float64(candidate.Successful))
}

// comparePerSignalHistoryIndex measures the index most affected by native signal identifiers.
func (c *comparison) comparePerSignalHistoryIndex(baseline, candidate benchreport.Report, first, last benchreport.PostgresTableDiagnostics) {
	const name = "signal_events_signal_id_occurred_at_idx"
	beforeStart, hadStart := first.Before.Indexes[name]
	beforeEnd, hadEnd := first.After.Indexes[name]
	afterStart, hasStart := last.Before.Indexes[name]
	afterEnd, hasEnd := last.After.Indexes[name]
	if !hadStart || !hadEnd || !hasStart || !hasEnd {
		return
	}
	c.compareValue("Per-signal history index end bytes", float64(beforeEnd), float64(afterEnd))
	c.compareValue("Per-signal history index growth bytes/ping", float64(beforeEnd-beforeStart)/float64(baseline.Successful), float64(afterEnd-afterStart)/float64(candidate.Successful))
	c.compareValue("Event heap growth bytes/ping", float64(first.After.HeapBytes-first.Before.HeapBytes)/float64(baseline.Successful), float64(last.After.HeapBytes-last.Before.HeapBytes)/float64(candidate.Successful))
}
