package metrics

import (
	"strings"
	"testing"
)

func TestCounterDeltas(t *testing.T) {
	t.Parallel()
	key := "echo_db_pool_acquires_total"
	t.Run("counter difference", func(t *testing.T) {
		t.Parallel()

		got, err := Deltas(map[string]float64{key: 5}, map[string]float64{key: 12})
		if err != nil || got[key] != 7 {
			t.Fatalf("got %v, %v", got, err)
		}
	})
	t.Run("counter reset", func(t *testing.T) {
		t.Parallel()

		if _, err := Deltas(map[string]float64{key: 5}, map[string]float64{key: 1}); err == nil {
			t.Fatal("expected reset error")
		}
	})
	t.Run("missing series", func(t *testing.T) {
		t.Parallel()

		if _, err := Deltas(map[string]float64{key: 5}, nil); err == nil {
			t.Fatal("expected missing series error")
		}
	})
}

func TestOptionalRoleDiagnostics(t *testing.T) {
	t.Parallel()
	counters := make(map[string]float64)
	for _, key := range DiagnosticCounters {
		if strings.HasPrefix(key, "echo_ingestion_") || strings.HasPrefix(key, "echo_maintenance_") {
			continue
		}
		counters[key] = 0
	}

	if err := RequireDiagnostics(counters); err != nil {
		t.Fatal(err)
	}

	key := "echo_ingestion_batch_size_count"

	deltas, err := Deltas(map[string]float64{key: 1}, map[string]float64{key: 3})
	if err != nil || deltas[key] != 2 {
		t.Fatalf("got %v, %v", deltas, err)
	}
}

func TestMaintenanceCounterDeltas(t *testing.T) {
	t.Parallel()
	key := `echo_maintenance_deleted_rows_total{category="pings"}`

	deltas, err := Deltas(map[string]float64{key: 100}, map[string]float64{key: 4100})
	if err != nil || deltas[key] != 4000 {
		t.Fatalf("incorrect maintenance delta: %v, %v", deltas, err)
	}
}

func TestFallbackReasonCounters(t *testing.T) {
	t.Parallel()
	t.Run("older reports without reasons", func(t *testing.T) {
		t.Parallel()

		if err := VerifyFallbackReasons(map[string]float64{"echo_ingestion_fallback_pings_total": 3}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("complete attribution", func(t *testing.T) {
		t.Parallel()
		before, after := make(map[string]float64), make(map[string]float64)
		for _, key := range FallbackReasonCounters {
			before[key], after[key] = 10, 10
		}
		after[FallbackReasonCounters[0]] += 3
		after[FallbackReasonCounters[1]] += 2
		before["echo_ingestion_fallback_pings_total"] = 60
		after["echo_ingestion_fallback_pings_total"] = 65

		deltas, err := Deltas(before, after)
		if err != nil {
			t.Fatal(err)
		}

		if err := VerifyFallbackReasons(deltas); err != nil {
			t.Fatal(err)
		}

		deltas["echo_ingestion_fallback_pings_total"]++

		if err := VerifyFallbackReasons(deltas); err == nil {
			t.Fatal("accepted mismatched fallback counts")
		}
	})
	t.Run("partial attribution", func(t *testing.T) {
		t.Parallel()

		if err := VerifyFallbackReasons(map[string]float64{FallbackReasonCounters[0]: 0}); err == nil {
			t.Fatal("accepted incomplete reason series")
		}
	})
}
