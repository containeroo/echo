package diagnostics

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/report"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStatementDifference(t *testing.T) {
	t.Parallel()
	before := statementSnapshot{
		Reset: "same",
		Statements: map[string]report.StatementCost{
			"1": {
				Query:           "UPDATE",
				Calls:           100,
				ExecutionMillis: 200,
				Rows:            100,
				SharedHits:      500,
				WALBytes:        1000,
			},
			"2": {
				Query:           "SELECT",
				Calls:           5,
				ExecutionMillis: 20,
			},
		},
	}
	after := statementSnapshot{
		Reset: "same",
		Statements: map[string]report.StatementCost{
			"1": {
				Query:           "UPDATE",
				Calls:           110,
				ExecutionMillis: 250,
				Rows:            110,
				SharedHits:      600,
				WALBytes:        1500,
			},
			"2": before.Statements["2"],
			"3": {
				Query:           "INSERT",
				Calls:           10,
				ExecutionMillis: 100,
			},
		},
	}

	result, err := statementDifference(before, after)
	if err != nil || len(result) != 2 {
		t.Fatalf("unexpected deltas: %+v, %v", result, err)
	}

	if result[0].Query != "INSERT" || result[1].Calls != 10 || result[1].WALBytes != 500 || result[1].SharedHits != 100 || result[1].Rows != 10 || result[1].ExecutionMillis != 50 {
		t.Fatalf("incorrect ranking or delta: %+v", result)
	}
}

func TestStatementDifferenceRejectsReset(t *testing.T) {
	t.Parallel()
	before := statementSnapshot{Reset: "before"}

	if _, err := statementDifference(before, statementSnapshot{Reset: "after"}); err == nil {
		t.Fatal("expected reset error")
	}

	if _, err := statementDifference(before, statementSnapshot{Reset: "before", Dealloc: 1}); err == nil {
		t.Fatal("expected eviction error")
	}
}

func TestStatementDifferenceRejectsDecreasingCounters(t *testing.T) {
	t.Parallel()
	before := statementSnapshot{Reset: "same", Statements: map[string]report.StatementCost{"1": {Calls: 5}}}
	after := statementSnapshot{Reset: "same", Statements: map[string]report.StatementCost{"1": {Calls: 4}}}

	if _, err := statementDifference(before, after); err == nil {
		t.Fatal("expected decreasing counter error")
	}

	if _, err := statementDifference(before, statementSnapshot{Reset: "same"}); err == nil {
		t.Fatal("expected disappeared statement error")
	}
}

func TestActivityAggregation(t *testing.T) {
	t.Parallel()
	counts := make(map[report.BackendActivity]int64)
	mergeActivity(counts, []report.BackendActivity{
		{
			BackendType: "client backend",
			State:       "active",
			WaitType:    "LWLock",
			WaitEvent:   "WALInsert",
			Count:       2,
		},
		{
			BackendType: "checkpointer",
			WaitType:    "Activity",
			Count:       1,
		},
	})
	mergeActivity(counts, []report.BackendActivity{
		{
			BackendType: "client backend",
			State:       "active",
			WaitType:    "LWLock",
			WaitEvent:   "WALInsert",
			Count:       3,
		},
	})
	rows := sortedActivity(counts)
	if len(rows) != 2 || rows[0].Count != 5 || rows[0].WaitEvent != "WALInsert" || rows[1].Count != 1 {
		t.Fatalf("incorrect aggregation: %+v", rows)
	}
}

func TestCPUDifference(t *testing.T) {
	t.Parallel()
	start := time.Now()

	before, err := parseCPU([]byte("usage_usec 1000000\nnr_throttled 5\nthrottled_usec 2000\n"), start)
	if err != nil {
		t.Fatal(err)
	}

	after, err := parseCPU([]byte("usage_usec 9000000\nnr_throttled 7\nthrottled_usec 5000\n"), start.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}

	usage, err := cpuDifference(before, after)
	if err != nil || usage.MeanPercent() != 400 || usage.ThrottledPeriods != 2 || usage.ThrottledMicros != 3000 {
		t.Fatalf("unexpected CPU delta: %+v, %v", usage, err)
	}

	if _, err := cpuDifference(after, before); err == nil {
		t.Fatal("expected reversed counter error")
	}
}

func TestParseCPURejectsIncompleteAccounting(t *testing.T) {
	t.Parallel()

	if _, err := parseCPU([]byte("usage_usec 1\n"), time.Now()); err == nil {
		t.Fatal("expected missing counter error")
	}
}

func TestDisabledDiagnostics(t *testing.T) {
	t.Parallel()

	session, err := Start(context.Background(), "", 0)
	if err != nil || session != nil {
		t.Fatalf("unexpected disabled session: %v, %v", session, err)
	}

	session.Close()

	result, err := session.Finish(context.Background())
	if result != nil || err != nil {
		t.Fatalf("unexpected disabled result: %v, %v", result, err)
	}
}

func TestActivitySampleHistory(t *testing.T) {
	t.Parallel()
	var sample activitySample

	err := json.Unmarshal([]byte(`{"activity":[],"history":{"at":"2026-12-12T20:00:00+00:00","estimated_live_events":12345,"estimated_dead_events":100,"pruned_pings":4000,"event_relation_bytes":8192}}`), &sample)
	if err != nil || sample.History.At.IsZero() || sample.History.PrunedPings != 4000 || sample.History.EstimatedLiveEvents != 12345 || sample.History.EventRelationBytes != 8192 {
		t.Fatalf("unexpected history sample: %+v, %v", sample, err)
	}
}

// TestStatementRankingWindow checks that the time cutoff cannot hide a large WAL producer.
func TestStatementRankingWindow(t *testing.T) {
	t.Parallel()

	after := statementSnapshot{Statements: make(map[string]report.StatementCost)}
	for i := range statementLimit {
		key := strconv.Itoa(i)
		after.Statements[key] = report.StatementCost{Query: "SELECT", Calls: 1, ExecutionMillis: 10}
	}
	after.Statements["writer"] = report.StatementCost{Query: "INSERT", Calls: 1, ExecutionMillis: 1, WALBytes: 4096}

	costs, err := statementDifference(statementSnapshot{}, after)
	require.NoError(t, err)
	require.Len(t, costs, statementLimit+1)

	wal := report.RankStatementWAL(costs)
	require.Len(t, wal.Top, 1)
	assert.Equal(t, "INSERT", wal.Top[0].Query)
	assert.Equal(t, 4096.0, wal.TotalBytes)
}
