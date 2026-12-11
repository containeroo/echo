package endpoint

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

	t.Run("empty snapshot", func(t *testing.T) {
		t.Parallel()
		view := newExecutionHistoryView(signal.ExecutionHistory{}, time.Time{})
		assert.Empty(t, view.ChartPoints)
		assert.Empty(t, view.RuntimeChartLine())
	})
}
