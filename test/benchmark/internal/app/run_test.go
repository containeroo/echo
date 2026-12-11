package app

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRun(t *testing.T) {
	t.Parallel()

	t.Run("help", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		require.NoError(t, Run(context.Background(), []string{"--help"}, "dev", &stdout, &stderr))
		assert.Contains(t, stdout.String(), "concurrency")
		assert.Empty(t, stderr.String())
	})

	t.Run("version", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		require.NoError(t, Run(context.Background(), []string{"--version"}, "dev", &stdout, &stderr))
		assert.Contains(t, stdout.String(), "dev")
		assert.Empty(t, stderr.String())
	})

	t.Run("invalid arguments", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		require.Error(t, Run(context.Background(), []string{"--unknown"}, "dev", &stdout, &stderr))
		assert.Empty(t, stdout.String())
		assert.NotEmpty(t, stderr.String())
	})
}
