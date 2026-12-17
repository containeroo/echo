package harness

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRunHarness exercises the tinyflags command tree without allocating a stack.
func TestRunHarness(t *testing.T) {
	t.Parallel()

	t.Run("help lists all commands", func(t *testing.T) {
		t.Parallel()

		var stdout, stderr bytes.Buffer
		err := RunHarness(t.Context(), []string{"--help"}, &stdout, &stderr)
		require.NoError(t, err)

		assert.Contains(t, stdout.String(), "ingestion")
		assert.Contains(t, stdout.String(), "summary")
		assert.Contains(t, stdout.String(), "run")
	})

	t.Run("invalid repeats rejected before provisioning", func(t *testing.T) {
		t.Parallel()

		var stdout, stderr bytes.Buffer
		err := RunHarness(t.Context(), []string{"ingestion", "--repeats=0"}, &stdout, &stderr)
		require.Error(t, err)

		assert.Contains(t, stderr.String(), "repeats")
	})

	t.Run("summary reads explicit report patterns", func(t *testing.T) {
		t.Parallel()

		args := []string{"summary", "--results-dir", t.TempDir(), "--reports", "missing-*.json"}
		var stdout, stderr bytes.Buffer
		err := RunHarness(t.Context(), args, &stdout, &stderr)
		require.ErrorContains(t, err, "missing-*.json")
	})
}
