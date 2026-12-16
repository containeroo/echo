package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTestArguments(t *testing.T) {
	t.Parallel()

	t.Run("race mode retains fixture coverage", func(t *testing.T) {
		t.Parallel()

		args := testArguments(nil)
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

		args := testArguments([]string{
			"--coverage",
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
