// Package app runs the reliability suite against a supplied or disposable database.
package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/containeroo/echo/test/reliability/internal/cli"

	"github.com/containeroo/tinyflags"
)

// Run honors a CI-supplied database or provisions a disposable local one.
func Run(ctx context.Context, args []string, stderr io.Writer) error {
	config, err := cli.Parse(args)
	if err != nil {
		if tinyflags.IsHelpRequested(err) {
			_, err := fmt.Fprint(os.Stdout, err)
			return err
		}

		return err
	}

	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()

	arguments := testArguments(config.Coverage, config.Packages)

	if config.DatabaseURL != "" {
		if err := test(ctx, config.DatabaseURL, arguments); err != nil {
			fmt.Fprintln(os.Stderr, "reliability:", err)
			return err
		}

		return nil
	}

	if err := testDisposableDatabase(ctx, arguments); err != nil {
		fmt.Fprintln(os.Stderr, "reliability:", err)
		return err
	}

	return nil
}

// testArguments retains the race and coverage modes of the former shell entry point.
func testArguments(coverage bool, packages []string) []string {
	if coverage {
		return append([]string{
			"test",
			"-coverpkg=./internal/...,./pkg/...",
			"-coverprofile=coverage.out",
			"-covermode=atomic",
			"-count=1",
			"-parallel=4",
			"-timeout=5m",
		}, packages...)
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
	command := exec.CommandContext(ctx, "go", args...)
	command.Env = append(os.Environ(), "ECHO_TEST_DATABASE_URL="+url)
	command.Stdout, command.Stderr = os.Stdout, os.Stderr

	return command.Run()
}
