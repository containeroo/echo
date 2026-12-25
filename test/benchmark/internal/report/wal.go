package report

import (
	"cmp"
	"slices"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
)

// printWALTimings reports cumulative WAL I/O time normalized by the actual operation counts.
func printWALTimings(output *Writer, counters map[string]float64) {
	for _, metric := range []metrics.Derived{metrics.WALWriteDuration, metrics.WALSyncDuration} {
		printAverage(output, counters, metric.Label, metric)
	}
}

// walStatementLimit bounds the independent WAL ranking stored in each report.
const walStatementLimit = 20

// StatementWAL covers measured top-level statements in the benchmark database.
type StatementWAL struct {
	// TotalBytes includes producers below the display and storage limits.
	TotalBytes float64 `json:"total_bytes"`
	// Top retains the highest WAL producers in descending byte order.
	Top []StatementCost `json:"top"`
}

// RankStatementWAL ranks positive WAL deltas without changing execution-time order.
func RankStatementWAL(costs []StatementCost) *StatementWAL {
	var result StatementWAL
	for _, cost := range costs {
		if cost.WALBytes <= 0 || cost.Calls <= 0 {
			continue
		}
		result.TotalBytes += cost.WALBytes
		result.Top = append(result.Top, cost)
	}

	slices.SortFunc(result.Top, func(a, b StatementCost) int {
		return cmp.Or(
			cmp.Compare(b.WALBytes, a.WALBytes),
			cmp.Compare(a.Query, b.Query),
			cmp.Compare(b.Calls, a.Calls),
		)
	})

	result.Top = slices.Clone(result.Top[:min(len(result.Top), walStatementLimit)])

	return &result
}

// PrintStatementWAL shows the full retained ranking for detailed runs and single-report replay.
func (r Report) PrintStatementWAL(output *Writer, widths ...int) {
	r.printStatementWAL(output, walStatementLimit, widths...)
}

// printStatementWAL normalizes statement deltas by committed pings, including batched writes.
func (r Report) printStatementWAL(output *Writer, limit int, widths ...int) {
	width := sqlWidth(widths)
	if r.Extended == nil || r.Committed <= 0 {
		return
	}

	wal := r.Extended.StatementWAL
	scope := "all measured statements"
	if wal == nil {
		wal = RankStatementWAL(r.Extended.Statements)
		scope = "partial, retained execution-time leaders only"
	}

	if wal.TotalBytes <= 0 || len(wal.Top) == 0 {
		return
	}

	pings := float64(r.Committed)

	output.Printf("\nSQL WAL (%s, %.1f B/ping)\n", scope, wal.TotalBytes/pings)
	output.Printf("%9s %8s %11s %10s  %s\n", "B/ping", "Share", "B/call", "Calls", "Operation       Statement")

	var shown float64
	for _, cost := range wal.Top[:min(len(wal.Top), limit)] {
		query := sqlSnippet(cost.Query, width)
		output.Printf("%9.1f %7.2f%% %11.1f %10d  %-15s %s\n",
			cost.WALBytes/pings,
			100*cost.WALBytes/wal.TotalBytes,
			cost.WALBytes/float64(cost.Calls),
			cost.Calls,
			statementLabel(cost), query,
		)
		shown += cost.WALBytes
	}

	if rest := wal.TotalBytes - shown; rest > 0 {
		output.Printf("%9.1f %7.2f%% %11s %10s  Other statements\n", rest/pings, 100*rest/wal.TotalBytes, "-", "-")
	}
}
