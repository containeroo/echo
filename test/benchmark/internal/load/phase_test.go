package load

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRunWorkers(t *testing.T) {
	t.Parallel()
	const count = 16
	var calls [count]atomic.Int64
	runWorkers(count, func(worker int) { calls[worker].Add(1) })
	for i := range calls {
		assert.Equal(t, int64(1), calls[i].Load())
	}
}

func TestPhaseMeasurement(t *testing.T) {
	t.Parallel()
	t.Run("without timeline", func(t *testing.T) {
		t.Parallel()
		phase, _ := beginPhase(context.Background(), false)
		part := newWorkerResult(1)
		part.Replicas[0]++
		part.recordSuccess(time.Millisecond)
		result := phase.finish([]*Result{part}, 1)
		assert.Equal(t, int64(1), result.Successful)
		assert.Equal(t, []int64{1}, result.Replicas)
		assert.Empty(t, result.SuccessfulPerSecond)
		assert.NotNil(t, result.Client)
	})
	t.Run("with timeline", func(t *testing.T) {
		t.Parallel()
		phase, _ := beginPhase(context.Background(), true)
		part := newWorkerResult(1)
		part.Replicas[0]++
		part.recordSuccess(time.Millisecond)
		phase.timeline.add(completionBucket{count: 1})
		result := phase.finish([]*Result{part}, 1)
		assert.Equal(t, phase.start, result.StartedAt)
		assert.Equal(t, []int64{1}, result.SuccessfulPerSecond)
	})
}
