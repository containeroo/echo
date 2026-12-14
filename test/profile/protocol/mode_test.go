package protocol

import (
	"testing"
	"time"
)

func TestMode(t *testing.T) {
	t.Parallel()
	t.Run("supported modes", func(t *testing.T) {
		t.Parallel()
		for _, mode := range []Mode{CPU, Allocs, Heap, Mutex, Block, Trace} {
			if !mode.Valid() || !mode.ValidDuration(time.Second) {
				t.Fatalf("unexpected invalid mode: %s", mode)
			}
		}
	})
	t.Run("duration bounds", func(t *testing.T) {
		t.Parallel()
		if CPU.ValidDuration(0) || CPU.ValidDuration(1500*time.Millisecond) || CPU.ValidDuration(MaxDuration+time.Second) || Trace.ValidDuration(MaxTraceDuration+time.Second) {
			t.Fatal("invalid profiling duration accepted")
		}
		if !CPU.ValidDuration(MaxDuration) || !Trace.ValidDuration(MaxTraceDuration) || Mode("unknown").Valid() {
			t.Fatal("invalid profiling bounds")
		}
	})
}
