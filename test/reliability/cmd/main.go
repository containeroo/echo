// Command reliability runs backend reliability tests against an isolated PostgreSQL container.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

// main propagates cancellation to test processes and preserves their exit status.
func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "reliability:", err)

		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() > 0 {
			os.Exit(exit.ExitCode())
		}

		os.Exit(1)
	}
}

// run honors a CI-supplied database or provisions a disposable local one.
func run(ctx context.Context, args []string) error {
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()

	if url := os.Getenv("ECHO_TEST_DATABASE_URL"); url != "" {
		return test(ctx, url, args)
	}

	return testDisposableDatabase(ctx, args)
}

// testArguments retains the race and coverage modes of the former shell entry point.
func testArguments(args []string) []string {
	if len(args) > 0 && args[0] == "--coverage" {
		return append([]string{
			"test",
			"-coverpkg=./internal/...,./pkg/...",
			"-coverprofile=coverage.out",
			"-covermode=atomic",
			"-count=1",
			"-parallel=4",
			"-timeout=5m",
		}, args[1:]...)
	}
	return []string{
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
	}
}

// test runs the Go test process against the selected database.
func test(ctx context.Context, url string, args []string) error {
	command := exec.CommandContext(ctx, "go", testArguments(args)...)
	command.Env = append(os.Environ(), "ECHO_TEST_DATABASE_URL="+url)
	command.Stdout, command.Stderr = os.Stdout, os.Stderr

	return command.Run()
}
