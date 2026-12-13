package report

import (
	"fmt"
	"io"
)

// printWALTimings reports cumulative WAL I/O time normalized by the actual operation counts.
func printWALTimings(output io.Writer, counters map[string]float64) {
	for _, operation := range []string{"write", "sync"} {
		elapsed, ok := counters["wal_"+operation+"_ms"]
		if count := counters["wal_"+operation+"s"]; ok && count > 0 {
			_, _ = fmt.Fprintf(output, "Mean WAL %s (ms): %.3f\n", operation, elapsed/count)
		}
	}
}
