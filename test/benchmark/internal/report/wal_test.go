package report

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestRankStatementWAL(t *testing.T) {
	t.Parallel()

	t.Run("retains fast writes beyond the execution time cutoff", func(t *testing.T) {
		t.Parallel()
		costs := make([]StatementCost, walStatementLimit)
		for i := range costs {
			costs[i] = StatementCost{Query: "slow", Calls: 1, ExecutionMillis: 100, WALBytes: 10}
		}
		costs = append(costs, StatementCost{Query: "fast", Calls: 2, ExecutionMillis: 1, WALBytes: 500})
		wal := RankStatementWAL(costs)
		require.Len(t, wal.Top, walStatementLimit)
		assert.Equal(t, "fast", wal.Top[0].Query)
		assert.Equal(t, 700.0, wal.TotalBytes)
		assert.Equal(t, "slow", costs[0].Query)
	})

	t.Run("orders ties by SQL and excludes reads without WAL", func(t *testing.T) {
		t.Parallel()
		wal := RankStatementWAL([]StatementCost{
			{Query: "UPDATE", Calls: 2, WALBytes: 20},
			{Query: "SELECT", Calls: 10},
			{Query: "INSERT", Calls: 1, WALBytes: 20},
		})
		require.Len(t, wal.Top, 2)
		assert.Equal(t, "INSERT", wal.Top[0].Query)
	})
}

func TestPrintStatementWAL(t *testing.T) {
	t.Parallel()
	t.Run("separates per ping and per call denominators", func(t *testing.T) {
		t.Parallel()
		wal := RankStatementWAL([]StatementCost{
			{Query: "INSERT\n INTO events", Calls: 2, WALBytes: 600},
			{Query: "UPDATE state", Calls: 1, WALBytes: 200},
		})
		r := Report{Committed: 100, Extended: &ExtendedDiagnostics{StatementWAL: wal}}
		var out bytes.Buffer
		r.printStatementWAL(NewWriter(&out), 1)
		text := strings.Join(strings.Fields(out.String()), " ")
		assert.Contains(t, text, `6.0 75.00% 300.0 2 "INSERT INTO events"`)
		assert.Contains(t, text, "2.0 25.00% - - Other statements")
		assert.NotContains(t, text, "UPDATE state")
	})

	t.Run("labels legacy reports as partial", func(t *testing.T) {
		t.Parallel()
		r := Report{Committed: 5, Extended: &ExtendedDiagnostics{Statements: []StatementCost{{Query: "UPDATE", Calls: 1, WALBytes: 25}}}}
		var out bytes.Buffer
		r.PrintStatementWAL(NewWriter(&out))
		assert.Contains(t, out.String(), "partial")
		assert.Contains(t, out.String(), "5.0 B/ping")
	})

	t.Run("omits unavailable measurements", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		output := NewWriter(&out)
		Report{Committed: 1}.PrintStatementWAL(output)
		Report{Committed: 1, Extended: &ExtendedDiagnostics{}}.PrintStatementWAL(output)
		Report{Extended: &ExtendedDiagnostics{StatementWAL: RankStatementWAL([]StatementCost{{Calls: 1, WALBytes: 3}})}}.PrintStatementWAL(output)
		assert.Empty(t, out.String())
	})
}
