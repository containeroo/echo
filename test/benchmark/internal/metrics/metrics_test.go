package metrics

import (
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
