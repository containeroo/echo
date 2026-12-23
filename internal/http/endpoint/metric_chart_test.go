package endpoint

import (
	"bytes"
	"log/slog"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMetricChart(t *testing.T) {
	t.Parallel()

	pages, err := NewPages(testPagesConfig(t, "", slog.Default(), ""))
	require.NoError(t, err)

	zero := 0.0
	metric := signal.Metric{Name: "files_failed", Unit: "files", Conditions: []signal.MetricCondition{{Operator: "eq", Value: &zero}}}

	t.Run("chart shows the threshold violation", func(t *testing.T) {
		t.Parallel()

		now := time.Now()
		chart := newMetricChart(signal.MetricSeries{
			Metric:  metric,
			Streaks: []int{1},
			Samples: []signal.MetricSample{
				{At: now, Value: 0},
				{At: now.Add(time.Minute), Value: 2},
			},
		})
		data := historyData{MetricCharts: []metricChart{chart}}
		var body bytes.Buffer
		require.NoError(t, pages.templates["signal-detail"].ExecuteTemplate(&body, "signal-metrics", data))
		assert.Contains(t, body.String(), "Alert active")
		assert.Contains(t, body.String(), "2 files")
		assert.Contains(t, body.String(), "10.00,110.00 590.00,10.00")
		assert.NotContains(t, body.String(), "ZgotmplZ")
	})

	t.Run("editor preserves a zero threshold", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer

		editor := signalFormData{SignalEdit: &signal.Record{Metrics: []signal.Metric{metric}}}
		require.NoError(t, pages.templates["signal-detail"].ExecuteTemplate(&body, "metric-editor", editor))
		assert.Contains(t, body.String(), `value="files_failed"`)
		assert.Contains(t, body.String(), `value="eq" selected`)
		assert.Contains(t, body.String(), `value="0"`)
	})
}
