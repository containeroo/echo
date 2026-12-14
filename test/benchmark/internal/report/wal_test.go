package report

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrintWALTimings(t *testing.T) {
	t.Parallel()
	t.Run("timed operations", func(t *testing.T) {
		t.Parallel()
		var output bytes.Buffer
		printWALTimings(NewWriter(&output), map[string]float64{"wal_writes": 4, "wal_write_ms": 2, "wal_syncs": 2, "wal_sync_ms": 6})
		if !strings.Contains(output.String(), "Mean WAL write (ms): 0.500") || !strings.Contains(output.String(), "Mean WAL sync (ms): 3.000") {
			t.Fatal(output.String())
		}
	})
	t.Run("missing or zero counts", func(t *testing.T) {
		t.Parallel()
		var output bytes.Buffer
		printWALTimings(NewWriter(&output), map[string]float64{"wal_writes": 4, "wal_sync_ms": 6, "wal_syncs": 0})
		if output.Len() != 0 {
			t.Fatal(output.String())
		}
	})
}
