package suite

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/report"
)

// TestSuite exercises the real report reader without provisioning Docker.
func TestSuite(t *testing.T) {
	t.Parallel()

	t.Run("repeat and replay", func(t *testing.T) {
		t.Parallel()

		base := config.Harness{
			Results:   t.TempDir(),
			QueueSize: 4096,
		}

		var out bytes.Buffer
		var dir string
		calls := 0

		err := Run(t.Context(), &out, base, 2, func(_ context.Context, s config.Harness) error {
			calls++
			dir = s.Results

			p := profiles(4096)[(calls-1)%6]
			require.Equal(t, p.Size, s.BatchSize)
			require.Equal(t, p.Delay, s.BatchDelay)
			require.Equal(t, p.Workers, s.Workers)

			count := int64(100 + calls)
			r := report.Report{
				SchemaVersion:  report.SchemaVersion,
				Ingestion:      &p,
				ElapsedSeconds: 1,
				Successful:     count,
				Committed:      count,
				PingsPerSecond: float64(count),
			}

			return report.Write(filepath.Join(dir, s.Output), r)
		})
		require.NoError(t, err)

		assert.Equal(t, 12, calls)
		assert.Contains(t, out.String(), "109.0 committed pings/s")

		var replay bytes.Buffer
		require.NoError(t, Summary(&replay, dir, ""))

		assert.Contains(t, out.String(), replay.String())
	})

	t.Run("uncommitted reports cannot win", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		r := report.Report{
			SchemaVersion:  report.SchemaVersion,
			ElapsedSeconds: 1,
			Successful:     2,
			Committed:      1,
			PingsPerSecond: 2,
		}
		data, err := json.Marshal(r)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.json"), data, 0o600))

		var out bytes.Buffer
		require.Error(t, Summary(&out, dir, "*.json"))

		assert.Contains(t, out.String(), "FAILED bad.json")
		assert.NotContains(t, out.String(), "Highest median")
	})

	t.Run("stop at first failed fixture", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		failure := errors.New("fixture failed")
		base := config.Harness{
			Results:   t.TempDir(),
			QueueSize: 4096,
		}

		err := Run(t.Context(), &out, base, 1, func(context.Context, config.Harness) error { return failure })
		require.ErrorIs(t, err, failure)

		assert.Contains(t, out.String(), "FAILED 000001")
	})
}
