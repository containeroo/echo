package load

import (
	"testing"
	"time"
)

func TestPercentile(t *testing.T) {
	t.Parallel()
	stats := Result{Successful: 100}
	stats.histogram[1] = 50
	stats.histogram[4] = 45
	stats.histogram[15] = 5
	if stats.percentile(50) != "1ms" || stats.percentile(95) != "4ms" || stats.percentile(99) != "15ms" {
		t.Fatal("incorrect nearest-rank percentile")
	}
}

func TestMerge(t *testing.T) {
	t.Parallel()

	combined := Result{failures: make(map[string]int64)}
	first := Result{failures: map[string]int64{"HTTP 503": 2}}
	first.recordSuccess(time.Microsecond)
	second := Result{failures: map[string]int64{"HTTP 503": 1, "transport error": 1}}
	second.recordSuccess(2 * time.Millisecond)
	combined.merge(&first)
	combined.merge(&second)

	if combined.Successful != 2 || combined.Failed() != 4 {
		t.Fatal("incorrect merged request counts")
	}
	if combined.percentile(50) != "1ms" || combined.percentile(99) != "2ms" {
		t.Fatal("incorrect merged latency distribution")
	}
}
