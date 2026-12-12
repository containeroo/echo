package load

import (
	"reflect"
	"testing"
	"time"
)

func TestCompletionTimeline(t *testing.T) {
	t.Parallel()
	start := time.Now()
	timeline := &completionTimeline{start: start, counts: make(map[int]int64)}
	var first, second completionBucket
	first.record(timeline, start.Add(100*time.Millisecond))
	first.record(timeline, start.Add(200*time.Millisecond))
	second.record(timeline, start.Add(400*time.Millisecond))
	first.record(timeline, start.Add(2*time.Second))
	second.record(timeline, start.Add(3*time.Second))
	timeline.add(first)
	timeline.add(second)
	if got := timeline.samples(3100 * time.Millisecond); !reflect.DeepEqual(got, []int64{3, 0, 1, 1}) {
		t.Fatalf("unexpected timeline: %v", got)
	}
}
