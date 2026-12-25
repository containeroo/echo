package frontend

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExecutionHistoryView(t *testing.T) {
	t.Parallel()

	t.Run("projects measurements without mutating the history", func(t *testing.T) {
		t.Parallel()
		from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		history := signal.ExecutionHistory{
			Now: from.Add(time.Hour),
			Points: []signal.RunPoint{
				{At: from, Duration: time.Minute},
				{At: from.Add(time.Hour), Duration: 2 * time.Minute},
			},
		}
		view := newExecutionHistoryView(history, from)
		require.Len(t, view.ChartPoints, 2)
		assert.Equal(t, 2*time.Minute, view.ChartMaximum)
		assert.Equal(t, "10.00,60.00 590.00,10.00", view.RuntimeChartLine())
		assert.Equal(t, history.Points[0], view.ChartPoints[0].RunPoint)
		assert.Equal(t, history, view.ExecutionHistory)
	})

	t.Run("clips timestamps and handles zero runtime", func(t *testing.T) {
		t.Parallel()
		now := time.Now()
		history := signal.ExecutionHistory{
			Now: now,
			Points: []signal.RunPoint{
				{At: now.Add(-time.Second)}, {At: now.Add(time.Second)},
			},
		}
		view := newExecutionHistoryView(history, now)
		assert.Equal(t, "10.00,110.00 590.00,110.00", view.RuntimeChartLine())
		assert.Zero(t, view.ChartMaximum)
	})

	t.Run("whole-window p95 exceeds all recent points", func(t *testing.T) {
		t.Parallel()
		history := signal.ExecutionHistory{
			Statistics: signal.RunStatistics{
				Median: time.Second,
				P95:    4 * time.Second,
			},
			Points: []signal.RunPoint{{Duration: 2 * time.Second}},
		}

		view := newExecutionHistoryView(history, time.Time{})
		require.Len(t, view.ChartPoints, 1)
		assert.Equal(t, 4*time.Second, view.ChartMaximum)
		assert.Equal(t, chartTop, view.DurationY(history.Statistics.P95))
		assert.Equal(t, 85.0, view.DurationY(history.Statistics.Median))
		assert.Equal(t, 60.0, view.ChartPoints[0].Y)
	})

	t.Run("empty snapshot", func(t *testing.T) {
		t.Parallel()
		view := newExecutionHistoryView(signal.ExecutionHistory{}, time.Time{})
		assert.Empty(t, view.ChartPoints)
		assert.Empty(t, view.RuntimeChartLine())
	})
}

func TestExecutionBaselineChart(t *testing.T) {
	t.Parallel()
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	baseline := time.Minute
	history := signal.ExecutionHistory{
		Now: from.Add(3 * time.Hour),
		Points: []signal.RunPoint{
			{At: from, Duration: time.Second, RuntimeBaseline: &baseline},
			{At: from.Add(time.Hour), Duration: time.Second},
			{At: from.Add(2 * time.Hour), Duration: 2 * time.Second, RuntimeBaseline: &baseline},
			{At: from.Add(3 * time.Hour), Duration: 3 * time.Second, RuntimeBaseline: &baseline},
		},
	}
	view := newExecutionHistoryView(history, from)
	assert.True(t, view.HasBaseline)
	assert.Equal(t, time.Minute, view.ChartMaximum)
	assert.Equal(t, "M10.00,10.00 h0.01 M396.67,10.00 h0.01 L590.00,10.00", view.BaselineChartPath())
	assert.Empty(t, newExecutionHistoryView(signal.ExecutionHistory{}, from).BaselineChartPath())
}
