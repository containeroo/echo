package frontend

import (
	"fmt"
	"strings"
	"time"

	"github.com/containeroo/echo/internal/signal"
)

const (
	// chartLeft is the left edge of the SVG time axis.
	chartLeft = 10.0
	// chartRight is the right edge of the time axis.
	chartRight = 590.0
	// chartTop is the maximum-runtime position on the SVG vertical axis.
	chartTop = 10.0
	// chartBottom is the zero-runtime position on the SVG vertical axis.
	chartBottom = 110.0
)

// executionChartPoint adds presentation coordinates to a measured execution.
type executionChartPoint struct {
	// RunPoint contains the original measurement and outcome.
	signal.RunPoint
	// X is the horizontal SVG coordinate.
	X float64
	// Y is the vertical SVG coordinate.
	Y float64
	// BaselineY projects the recorded comparison median on the same scale.
	BaselineY float64
}

// executionHistoryView combines execution statistics with a browser-only chart projection.
type executionHistoryView struct {
	// ExecutionHistory contains the unchanged repository snapshot.
	signal.ExecutionHistory
	// ChartPoints contains chart coordinates without modifying the underlying measurements.
	ChartPoints []executionChartPoint
	// HasBaseline reports whether any chart point has a recorded comparison.
	HasBaseline bool
	// ChartMaximum is the upper bound for the points and whole-window reference lines.
	ChartMaximum time.Duration
}

// newExecutionHistoryView maps measurements into the fixed SVG viewport.
func newExecutionHistoryView(history signal.ExecutionHistory, from time.Time) executionHistoryView {
	view := executionHistoryView{
		ExecutionHistory: history,
		ChartMaximum:     max(history.Statistics.Median, history.Statistics.P95),
		ChartPoints:      make([]executionChartPoint, 0, len(history.Points)),
	}

	for _, point := range history.Points {
		view.ChartMaximum = max(view.ChartMaximum, point.Duration)
		if point.RuntimeBaseline != nil {
			view.ChartMaximum = max(view.ChartMaximum, *point.RuntimeBaseline)
			view.HasBaseline = true
		}
	}

	// Avoid zero denominators for an empty or zero-duration window.
	window := float64(max(time.Nanosecond, history.Now.Sub(from)))
	for _, point := range history.Points {
		fraction := float64(point.At.Sub(from)) / window
		projected := executionChartPoint{
			RunPoint: point,
			X:        chartLeft + (chartRight-chartLeft)*min(1, max(0, fraction)),
			Y:        view.DurationY(point.Duration),
		}
		if point.RuntimeBaseline != nil {
			projected.BaselineY = view.DurationY(*point.RuntimeBaseline)
		}
		view.ChartPoints = append(view.ChartPoints, projected)
	}

	return view
}

// DurationY places measured runs and percentiles on the same vertical scale.
func (v executionHistoryView) DurationY(duration time.Duration) float64 {
	maximum := max(time.Nanosecond, v.ChartMaximum)
	fraction := float64(duration) / float64(maximum)

	return chartBottom - (chartBottom-chartTop)*min(1, max(0, fraction))
}

// RuntimeChartLine returns chronological SVG coordinates for the runtime polyline.
func (v executionHistoryView) RuntimeChartLine() string {
	points := make([]string, 0, len(v.ChartPoints))
	for _, point := range v.ChartPoints {
		points = append(points, fmt.Sprintf("%.2f,%.2f", point.X, point.Y))
	}
	return strings.Join(points, " ")
}

// BaselineChartPath joins adjacent recorded baselines without inventing values for missing samples.
func (v executionHistoryView) BaselineChartPath() string {
	parts := make([]string, 0, len(v.ChartPoints))
	previous := false
	for _, point := range v.ChartPoints {
		if point.RuntimeBaseline == nil {
			previous = false
			continue
		}
		if !previous {
			// A tiny segment with a round cap keeps isolated measurements visible.
			parts = append(parts, fmt.Sprintf("M%.2f,%.2f h0.01", point.X, point.BaselineY))
			previous = true
			continue
		}
		parts = append(parts, fmt.Sprintf("L%.2f,%.2f", point.X, point.BaselineY))
	}
	return strings.Join(parts, " ")
}
