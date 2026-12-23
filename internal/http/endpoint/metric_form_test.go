package endpoint

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMetricsFromForm(t *testing.T) {
	t.Parallel()

	t.Run("conditions stay with their metric across unmonitored rows", func(t *testing.T) {
		t.Parallel()

		metrics, err := metricsFromForm(url.Values{
			"metric_name":     {"errors", "size", "rows"},
			"metric_unit":     {"", "bytes", ""},
			"metric_count":    {"1", "0", "2"},
			"metric_operator": {"eq", "gt", "lt"},
			"metric_value":    {"0", "10", "500"},
			"metric_streak":   {"2", "1", "3"},
		})
		require.NoError(t, err)

		require.Len(t, metrics, 3)
		failures, size, rows := metrics[0], metrics[1], metrics[2]
		require.Len(t, failures.Conditions, 1)
		assert.Equal(t, 0.0, *failures.Conditions[0].Value)
		assert.Empty(t, size.Conditions)
		assert.Equal(t, "bytes", size.Unit)
		require.Len(t, rows.Conditions, 2)
		lower, upper := rows.Conditions[0], rows.Conditions[1]
		assert.Equal(t, "gt", lower.Operator)
		assert.Equal(t, 500.0, *upper.Value)
		assert.Equal(t, 3, upper.Consecutive)
	})

	t.Run("missing threshold rejects the entire submission", func(t *testing.T) {
		t.Parallel()

		metrics, err := metricsFromForm(url.Values{
			"metric_name": {"rows"}, "metric_unit": {""}, "metric_count": {"1"},
			"metric_operator": {"gt"}, "metric_streak": {"1"},
		})
		require.Error(t, err)
		assert.Nil(t, metrics)
	})
}
