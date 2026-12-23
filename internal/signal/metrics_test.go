package signal

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMetricCondition(t *testing.T) {
	t.Parallel()

	limit := 5.0

	t.Run("consecutive failures latch until recovery", func(t *testing.T) {
		t.Parallel()

		c := MetricCondition{Operator: "gte", Value: &limit, Consecutive: 2}

		streak, event := c.Observe(0, 4)
		assert.Equal(t, 1, streak)
		assert.Empty(t, event)

		streak, event = c.Observe(streak, 5)
		assert.Zero(t, streak)
		assert.Empty(t, event)

		streak, event = c.Observe(1, 4)
		assert.Equal(t, EventMetricFailed, event)

		streak, event = c.Observe(streak, 3)
		assert.Equal(t, 2, streak)
		assert.Empty(t, event)

		streak, event = c.Observe(streak, 6)
		assert.Equal(t, EventMetricRecovered, event)
		assert.Zero(t, streak)

		_, event = c.Observe(streak, 6)
		assert.Empty(t, event)
	})

	t.Run("comparison boundaries", func(t *testing.T) {
		t.Parallel()

		passes := func(op string, v float64) bool { return (MetricCondition{Operator: op, Value: &limit}).passes(v) }
		assert.False(t, passes("gt", 5))
		assert.True(t, passes("gte", 5))
		assert.False(t, passes("lt", 5))
		assert.True(t, passes("lte", 5))
		assert.True(t, passes("eq", 5))
		assert.True(t, passes("ne", 4))
	})

	t.Run("invalid definitions cannot be saved", func(t *testing.T) {
		t.Parallel()

		m := Metric{Name: "size", Conditions: []MetricCondition{{Operator: "gt", Value: &limit}}}
		require.NoError(t, validateMetrics([]Metric{m}))
		require.Error(t, validateMetrics([]Metric{m, m}))
		require.Error(t, validateMetrics([]Metric{{Name: "size", Conditions: []MetricCondition{{Operator: "gt"}}}}))
		require.Error(t, validateMetrics([]Metric{{Name: "bad name"}}))
	})
}
