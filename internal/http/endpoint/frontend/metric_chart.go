package frontend

import (
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/containeroo/echo/internal/signal"
)

// metricChart projects one series into the execution chart viewport.
type metricChart struct {
	// Reported contains the page of observations beneath the complete chart.
	Reported []signal.MetricSample
	// Pager tracks the observation table independently of other metrics.
	Pager listPage
	signal.MetricSeries
	// Line contains the SVG points in chronological order.
	Line string
	// Minimum and Maximum include the configured thresholds.
	Minimum, Maximum float64
	// Latest is nil until the first retained report.
	Latest *signal.MetricSample
}

// loadMetricCharts reads samples only for the Metrics tab.
func loadMetricCharts(
	p *Pages,
	w http.ResponseWriter,
	r *http.Request,
	repo signal.ExecutionQueries,
	data *historyData,
	id string,
) bool {
	series, err := repo.MetricHistory(r.Context(), id)
	if err != nil {
		p.failure(r, w, err, "Unable to load signal metrics.")
		return false
	}

	for _, s := range series {
		data.MetricCharts = append(data.MetricCharts, newMetricChart(s))
	}

	return true
}

// newMetricChart includes thresholds in the scale so off-range values remain visible.
func newMetricChart(s signal.MetricSeries) metricChart {
	chart := metricChart{MetricSeries: s}
	if len(s.Samples) == 0 {
		return chart
	}

	chart.Latest = &s.Samples[len(s.Samples)-1]
	first := s.Samples[0]

	chart.Minimum, chart.Maximum = first.Value, first.Value

	for _, sample := range s.Samples {
		chart.Minimum = min(chart.Minimum, sample.Value)

		chart.Maximum = max(chart.Maximum, sample.Value)
	}

	for _, c := range s.Conditions {
		chart.Minimum = min(chart.Minimum, *c.Value)

		chart.Maximum = max(chart.Maximum, *c.Value)
	}

	var line strings.Builder
	span := chart.Latest.At.Sub(first.At)

	for i, sample := range s.Samples {
		fraction := float64(i) / float64(max(1, len(s.Samples)-1))
		if span > 0 {
			fraction = float64(sample.At.Sub(first.At)) / float64(span)
		}

		x := chartLeft + fraction*(chartRight-chartLeft)
		fmt.Fprintf(&line, "%.2f,%.2f ", x, chart.Y(sample.Value))
	}

	chart.Line = line.String()

	return chart
}

// Y scales before subtraction to avoid overflow across large negative and positive samples.
func (c metricChart) Y(v float64) float64 {
	if c.Maximum == c.Minimum {
		return (chartBottom + chartTop) / 2
	}

	scale := max(math.Abs(c.Maximum), math.Abs(c.Minimum))

	return chartTop + (chartBottom-chartTop)*(c.Maximum/scale-v/scale)/(c.Maximum/scale-c.Minimum/scale)
}

// Streak returns zero before a condition's first evaluation.
func (c metricChart) Streak(index int) int {
	if index >= len(c.Streaks) {
		return 0
	}

	return c.Streaks[index]
}
