package load

import (
	"sync"
	"time"
)

// completionTimeline accumulates per-worker completion buckets with bounded per-worker state.
type completionTimeline struct {
	start  time.Time     // Shared monotonic phase start.
	mu     sync.Mutex    // Protects merged second buckets.
	counts map[int]int64 // Counts indexed by elapsed whole seconds.
}

// completionBucket holds only the current second of one worker's completions.
type completionBucket struct {
	second int   // Elapsed whole seconds since admission started.
	count  int64 // Acknowledged requests in this bucket.
}

// record flushes a completed bucket only when a worker advances to a new second.
func (b *completionBucket) record(t *completionTimeline, finished time.Time) {
	second := int(finished.Sub(t.start) / time.Second)
	if second != b.second {
		t.add(*b)
		b.second = second
		b.count = 0
	}
	b.count++
}

// add merges one nonempty worker bucket into the shared timeline.
func (t *completionTimeline) add(b completionBucket) {
	if b.count == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.counts[b.second] += b.count
}

// samples returns consecutive counts, including empty seconds and the final partial drain bucket.
// Call only after all workers have flushed their final buckets.
func (t *completionTimeline) samples(elapsed time.Duration) []int64 {
	length := int(elapsed / time.Second)
	if elapsed%time.Second != 0 {
		length++
	}
	for second := range t.counts {
		length = max(length, second+1)
	}
	result := make([]int64, length)
	for second, count := range t.counts {
		result[second] = count
	}
	return result
}
