package runner

import (
	"bytes"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/test/benchmark/internal/report"
)

func TestRun(t *testing.T) {
	t.Parallel()

	t.Run("root help", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		require.NoError(t, Run(t.Context(), []string{"--help"}, "dev", strings.NewReader(""), &stdout, &stderr))
		assert.Contains(t, stdout.String(), "run")
		assert.Contains(t, stdout.String(), "compare")
		assert.Contains(t, stdout.String(), "load")
		assert.Empty(t, stderr.String())
	})

	t.Run("run help", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		require.NoError(t, Run(t.Context(), []string{"run", "--help"}, "dev", strings.NewReader(""), &stdout, &stderr))
		assert.Contains(t, stdout.String(), "--concurrency")
		assert.NotContains(t, stdout.String(), "--baseline")
		assert.Empty(t, stderr.String())
	})

	t.Run("compare help", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		require.NoError(t, Run(t.Context(), []string{"compare", "--help"}, "dev", strings.NewReader(""), &stdout, &stderr))
		assert.Contains(t, stdout.String(), "--baseline")
		assert.Contains(t, stdout.String(), "--candidate")
		assert.NotContains(t, stdout.String(), "--concurrency")
		assert.Empty(t, stderr.String())
	})

	t.Run("load help", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		require.NoError(t, Run(t.Context(), []string{"load", "--help"}, "dev", strings.NewReader(""), &stdout, &stderr))
		assert.Contains(t, stdout.String(), "load")
		assert.NotContains(t, stdout.String(), "--baseline")
		assert.Empty(t, stderr.String())
	})

	t.Run("version", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		require.NoError(t, Run(t.Context(), []string{"--version"}, "test-version", strings.NewReader(""), &stdout, &stderr))
		assert.Contains(t, stdout.String(), "test-version")
		assert.Empty(t, stderr.String())
	})

	t.Run("missing command", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		require.Error(t, Run(t.Context(), nil, "dev", strings.NewReader(""), &stdout, &stderr))
		assert.Contains(t, stderr.String(), "compare")
		assert.Empty(t, stdout.String())
	})

	t.Run("invalid arguments", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		require.Error(t, Run(t.Context(), []string{"run", "--unknown"}, "dev", strings.NewReader(""), &stdout, &stderr))
		assert.Empty(t, stdout.String())
		assert.NotEmpty(t, stderr.String())
	})

	t.Run("run dispatch", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		missing := filepath.Join(t.TempDir(), "missing-ids.txt")
		args := []string{
			"run",
			"--url=http://127.0.0.1:8080",
			"--metrics-url=http://127.0.0.1:8081/metrics",
			"--ids=" + missing,
		}
		require.ErrorContains(t, Run(t.Context(), args, "dev", strings.NewReader(""), &stdout, &stderr), missing)
		assert.Empty(t, stdout.String())
		assert.Contains(t, stderr.String(), missing)
	})
}

func TestCompareDispatch(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	baseline := filepath.Join(dir, "baseline.json")
	candidate := filepath.Join(dir, "candidate.json")
	fixture := report.Report{
		SchemaVersion: report.SchemaVersion,
		Workload: report.Workload{
			Signals:     1000,
			Concurrency: 32,
			Duration:    time.Second,
		},
		Successful:     100,
		Committed:      100,
		ElapsedSeconds: 1,
		PingsPerSecond: 100,
	}
	require.NoError(t, report.Write(baseline, fixture))
	fixture.Successful = 200
	fixture.Committed = 200
	fixture.PingsPerSecond = 200
	require.NoError(t, report.Write(candidate, fixture))

	var stdout, stderr bytes.Buffer
	args := []string{
		"compare",
		"--baseline=" + baseline,
		"--candidate=" + candidate,
	}
	require.NoError(t, Run(t.Context(), args, "dev", strings.NewReader(""), &stdout, &stderr))
	assert.Contains(t, stdout.String(), "+100.0%")
	assert.Empty(t, stderr.String())
}

func TestLoadDispatch(t *testing.T) {
	t.Parallel()

	t.Run("protocol initialization", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		input := strings.NewReader(`{"URLs":[["http://127.0.0.1:8080/ping/test"]],"Concurrency":1}`)
		require.NoError(t, Run(t.Context(), []string{"load"}, "dev", input, &stdout, &stderr))

		decoder := json.NewDecoder(&stdout)
		var ready bool
		require.NoError(t, decoder.Decode(&ready))
		assert.True(t, ready)
		require.ErrorIs(t, decoder.Decode(new(any)), io.EOF)
		assert.Empty(t, stderr.String())
	})

	t.Run("invalid protocol", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		require.ErrorContains(t, Run(t.Context(), []string{"load"}, "dev", strings.NewReader(`{}`), &stdout, &stderr), "invalid load session configuration")
		assert.Empty(t, stdout.String())
		assert.Contains(t, stderr.String(), "invalid load session configuration")
	})
}
