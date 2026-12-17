package suite

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/test/benchmark/internal/report"
)

// TestSummary checks report selection, comparison safety and incomplete runs.
func TestSummary(t *testing.T) {
	t.Parallel()

	t.Run("explicit baseline precedes overlapping patterns", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeSample(t, dir, "a.json", 100, 120, 64)
		writeSample(t, dir, "b.json", 100, 100, 128)

		names, err := reportNames(dir, "b.json *.json")
		require.NoError(t, err)
		assert.Equal(t, []string{"b.json", "a.json"}, names)

		var out bytes.Buffer
		err = Summary(&out, dir, "b.json *.json")
		require.NoError(t, err)

		assert.Contains(t, out.String(), "+20.00%")
		assert.Contains(t, out.String(), "Highest median: 64")
	})

	t.Run("workload mismatch suppresses ranking", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeSample(t, dir, "a.json", 100, 100, 64)
		writeSample(t, dir, "b.json", 100, 120, 128)
		writeSample(t, dir, "c.json", 200, 300, 128)

		var out bytes.Buffer
		err := Summary(&out, dir, "*.json")
		require.ErrorContains(t, err, "workload")

		assert.Contains(t, out.String(), "FAILED c.json")
		assert.NotContains(t, out.String(), "Highest median")
	})

	t.Run("manifest may not escape the suite directory", func(t *testing.T) {
		t.Parallel()

		_, err := manifestNames("../other.json")
		require.Error(t, err)
	})

	t.Run("manifest cannot count a repeat twice", func(t *testing.T) {
		t.Parallel()

		_, err := manifestNames("run.json\nrun.json")
		require.Error(t, err)
	})
}

// writeSample stores a verified one-second measurement for comparison tests.
func writeSample(t *testing.T, dir, name string, signals int, count int64, size int) {
	t.Helper()

	sample := report.Report{
		SchemaVersion:  report.SchemaVersion,
		Workload:       report.Workload{Signals: signals},
		Ingestion:      &report.IngestionSettings{Size: size, Workers: 2},
		ElapsedSeconds: 1,
		Successful:     count,
		Committed:      count,
		PingsPerSecond: float64(count),
	}

	err := report.Write(filepath.Join(dir, name), sample)
	require.NoError(t, err)
}
