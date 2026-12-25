package metrics

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVerifyReplicaCounters(t *testing.T) {
	t.Parallel()
	t.Run("matching acknowledgements", func(t *testing.T) {
		t.Parallel()
		before := []map[string]float64{{ReportCounter: 2}, {ReportCounter: 4}}
		after := []map[string]float64{{ReportCounter: 5}, {ReportCounter: 9}}
		committed, _, err := VerifyReplicaCounters(before, after, []int64{3, 5}, false)
		require.NoError(t, err)
		assert.Equal(t, int64(8), committed)
	})
	t.Run("missing acknowledgement", func(t *testing.T) {
		t.Parallel()
		_, _, err := VerifyReplicaCounters([]map[string]float64{{ReportCounter: 1}}, nil, nil, false)
		require.Error(t, err)
	})
	t.Run("mismatched acknowledgement", func(t *testing.T) {
		t.Parallel()
		_, _, err := VerifyReplicaCounters([]map[string]float64{{ReportCounter: 1}}, []map[string]float64{{ReportCounter: 3}}, []int64{1}, false)
		require.Error(t, err)
	})
}

func TestMergeObserverCounters(t *testing.T) {
	t.Parallel()
	t.Run("missing snapshot", func(t *testing.T) {
		t.Parallel()
		require.Error(t, MergeObserverCounters([]map[string]float64{{}}, nil, nil, false))
	})
	t.Run("unexpected commit", func(t *testing.T) {
		t.Parallel()
		require.Error(t, MergeObserverCounters([]map[string]float64{{ReportCounter: 1}}, []map[string]float64{{ReportCounter: 2}}, nil, false))
	})
}
