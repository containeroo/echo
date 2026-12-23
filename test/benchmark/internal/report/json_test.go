package report

import (
	"testing"

	"github.com/containeroo/echo/test/benchmark/internal/load"
	"github.com/stretchr/testify/assert"
)

func TestBurstReportVerification(t *testing.T) {
	t.Parallel()
	valid := Report{SchemaVersion: SchemaVersion, Workload: Workload{Signals: 2, Burst: true}, Burst: &load.BurstStats{}, Committed: 2, Successful: 2, ElapsedSeconds: 1, PingsPerSecond: 2}
	assert.True(t, valid.verified())

	t.Run("missing timings", func(t *testing.T) {
		t.Parallel()
		r := valid
		r.Burst = nil
		assert.False(t, r.verified())
	})
	t.Run("more signals than commits", func(t *testing.T) {
		t.Parallel()
		r := valid
		r.Workload.Signals++
		assert.False(t, r.verified())
	})
	t.Run("ordinary runs exclude burst timings", func(t *testing.T) {
		t.Parallel()
		r := valid
		r.Workload.Burst = false
		assert.False(t, r.verified())
		r.Burst = nil
		assert.True(t, r.verified())
	})
}
