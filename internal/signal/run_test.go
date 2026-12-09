package signal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseRunReport(t *testing.T) {
	t.Parallel()
	t.Run("start with UUID", func(t *testing.T) {
		t.Parallel()
		r, err := ParseRunReport("start", "A0000000-0000-4000-8000-000000000001")
		require.NoError(t, err)
		assert.Equal(t, RunStart, r.Action)
		assert.Equal(t, "a0000000-0000-4000-8000-000000000001", r.ID)
		assert.Nil(t, r.ExitCode)
	})
	t.Run("zero exit code", func(t *testing.T) {
		t.Parallel()
		r, err := ParseRunReport("0", "")
		require.NoError(t, err)
		require.NotNil(t, r.ExitCode)
		assert.Zero(t, *r.ExitCode)
		assert.Equal(t, RunSuccess, r.Action)
	})
	t.Run("nonzero exit code", func(t *testing.T) {
		t.Parallel()
		r, err := ParseRunReport("255", "")
		require.NoError(t, err)
		require.NotNil(t, r.ExitCode)
		assert.Equal(t, 255, *r.ExitCode)
		assert.Equal(t, RunFailure, r.Action)
		assert.Equal(t, "Non-zero exit code (255)", r.FailureReason())
	})
	t.Run("malformed report", func(t *testing.T) {
		t.Parallel()
		_, err := ParseRunReport("256", "")
		assert.ErrorIs(t, err, ErrInvalidRun)
		_, err = ParseRunReport("-1", "")
		assert.ErrorIs(t, err, ErrInvalidRun)
		_, err = ParseRunReport("01", "")
		assert.ErrorIs(t, err, ErrInvalidRun)
		_, err = ParseRunReport("start", "not-a-uuid")
		assert.ErrorIs(t, err, ErrInvalidRun)
		_, err = ParseRunReport("start", "z0000000-0000-4000-8000-000000000001")
		assert.ErrorIs(t, err, ErrInvalidRun)
		assert.ErrorIs(t, (RunReport{Action: RunStart, ExitCode: new(int)}).Validate(), ErrInvalidRun)
	})
}

func TestRunStatistics(t *testing.T) {
	t.Parallel()
	t.Run("success rate and missing runtime", func(t *testing.T) {
		t.Parallel()
		assert.Zero(t, (RunStatistics{}).SuccessRate())
		assert.Equal(t, 75.0, (RunStatistics{Total: 4, Succeeded: 3}).SuccessRate())
		assert.Equal(t, "—", (Run{}).Duration(time.Now()))
	})
	t.Run("runtime chart", func(t *testing.T) {
		t.Parallel()
		from := time.Now()
		points := []RunPoint{
			{
				At:       from,
				Duration: time.Minute,
			}, {
				At:       from.Add(time.Hour),
				Duration: 2 * time.Minute,
			},
		}
		ScaleRunPoints(points, from, from.Add(time.Hour))
		assert.Equal(t, 10.0, points[0].X)
		assert.Equal(t, 590.0, points[1].X)
		assert.Equal(t, 60.0, points[0].Y)
		assert.Equal(t, 10.0, points[1].Y)
		assert.Equal(t, "10.00,60.00 590.00,10.00", (ExecutionHistory{Points: points}).RuntimeChartLine())
	})
	t.Run("time windows", func(t *testing.T) {
		t.Parallel()
		window, err := ExecutionWindow("7d")
		require.NoError(t, err)
		assert.Equal(t, 7*24*time.Hour, window)
		_, err = ExecutionWindow("1y")
		assert.ErrorIs(t, err, ErrInvalidRun)
	})
}
