package app

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTestArguments(t *testing.T) {
	t.Parallel()

	t.Run("race mode retains fixture coverage", func(t *testing.T) {
		t.Parallel()

		args := testArguments(false, nil)
		assert.Equal(t, []string{
			"test",
			"-race",
			"-count=1",
			"-parallel=4",
			"-timeout=5m",
			"./internal/app",
			"./internal/http/auth",
			"./internal/signal",
			"./internal/postgres",
			"./internal/notification",
			"./test/internal/fixture",
		}, args)
	})

	t.Run("coverage mode forwards selected packages", func(t *testing.T) {
		t.Parallel()

		args := testArguments(true, []string{
			"./internal/...",
			"./test/...",
		})
		assert.Equal(t, []string{
			"test",
			"-coverpkg=./internal/...,./pkg/...",
			"-coverprofile=coverage.out",
			"-covermode=atomic",
			"-count=1",
			"-parallel=4",
			"-timeout=5m",
			"./internal/...",
			"./test/...",
		}, args)
	})
}

func TestRunWithSuppliedDatabase(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("ECHO_TEST_DATABASE_URL", "postgres://localhost/reliability")

	// Only the Go test process should run. Docker is deliberately absent from PATH.
	const checkDatabase = `#!/bin/sh
test "$1" = test && test "$ECHO_TEST_DATABASE_URL" = postgres://localhost/reliability
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go"), []byte(checkDatabase), 0o700))

	require.NoError(t, Run(t.Context(), nil, io.Discard))
}
