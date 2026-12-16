package cli

import (
	"testing"

	"github.com/containeroo/tinyflags"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommands(t *testing.T) {
	t.Parallel()

	t.Run("build", func(t *testing.T) {
		t.Parallel()

		_, err := commands().ParseRunner([]string{"build"})
		require.NoError(t, err)
	})

	t.Run("up", func(t *testing.T) {
		t.Parallel()

		args := []string{
			"up",
			"--state", "state.json",
			"--image", "echo-playwright:test",
			"--ports-directory", "ports",
			"--auth-mode", "proxy",
			"--registration=false",
		}

		_, err := commands().ParseRunner(args)
		require.NoError(t, err)
	})

	t.Run("missing state", func(t *testing.T) {
		t.Parallel()

		_, err := commands().ParseRunner([]string{"down"})
		require.Error(t, err)
	})

	t.Run("invalid mode", func(t *testing.T) {
		t.Parallel()

		args := []string{
			"up",
			"--state", "state.json",
			"--image", "echo-playwright:test",
			"--ports-directory", "ports",
			"--auth-mode", "invalid",
		}

		_, err := commands().ParseRunner(args)
		require.Error(t, err)
	})

	t.Run("invalid registration", func(t *testing.T) {
		t.Parallel()

		args := []string{
			"up",
			"--state", "state.json",
			"--image", "echo-playwright:test",
			"--ports-directory", "ports",
			"--registration=invalid",
		}

		_, err := commands().ParseRunner(args)
		require.Error(t, err)
	})

	t.Run("invalid profile", func(t *testing.T) {
		t.Parallel()

		args := []string{
			"seed",
			"--state", "state.json",
			"--profile", "invalid",
		}

		_, err := commands().ParseRunner(args)
		require.Error(t, err)
	})

	t.Run("seed accepts typed options", func(t *testing.T) {
		t.Parallel()

		args := []string{
			"seed",
			"--state", "state.json",
			"--profile", "screenshots",
			"--random-seed", "42",
			"--reference-time", "2026-12-16T08:00:00Z",
		}

		_, err := commands().ParseRunner(args)
		require.NoError(t, err)
	})

	t.Run("rejects old positional protocol", func(t *testing.T) {
		t.Parallel()

		_, err := commands().ParseRunner([]string{"down", "state.json"})
		require.Error(t, err)
	})

	t.Run("help", func(t *testing.T) {
		t.Parallel()

		_, err := commands().ParseRunner([]string{"up", "--help"})
		assert.True(t, tinyflags.IsHelpRequested(err))
	})
}
