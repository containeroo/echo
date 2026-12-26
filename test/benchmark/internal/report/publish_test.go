package report

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPublish(t *testing.T) {
	t.Parallel()
	valid := Report{SchemaVersion: SchemaVersion, Successful: 2, Committed: 2, ElapsedSeconds: 1, PingsPerSecond: 2}

	t.Run("rejects inconsistent throughput before printing or replacing a report", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "result.json")
		require.NoError(t, Write(path, valid))
		invalid := valid
		invalid.PingsPerSecond++
		var output bytes.Buffer
		require.ErrorIs(t, invalid.Publish(config.Config{OutputFile: path}, NewWriter(&output)), errUnverified)
		assert.Empty(t, output.String())
		require.ErrorIs(t, Write(path, invalid), errUnverified)
		saved, err := Read(path)
		require.NoError(t, err)
		assert.Equal(t, valid, saved)
	})

	t.Run("rejects invalid console-only results", func(t *testing.T) {
		t.Parallel()
		var output bytes.Buffer
		invalid := valid
		invalid.Committed++
		require.ErrorIs(t, invalid.Publish(config.Config{}, NewWriter(&output)), errUnverified)
		assert.Empty(t, output.String())
	})
}
