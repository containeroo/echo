package compare

import "io"

// compareWALTimings compares operation latencies only when timing and nonzero counts are available.
func compareWALTimings(output io.Writer, baseline, candidate map[string]float64) {
	for _, operation := range []string{"write", "sync"} {
		first, ok := baseline["wal_"+operation+"_ms"]
		last, exists := candidate["wal_"+operation+"_ms"]
		firstCount, lastCount := baseline["wal_"+operation+"s"], candidate["wal_"+operation+"s"]
		if ok && exists && firstCount > 0 && lastCount > 0 {
			compareValue(output, "Mean WAL "+operation+" (ms)", first/firstCount, last/lastCount)
		}
	}
}
