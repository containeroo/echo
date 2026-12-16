// Command reliability runs backend reliability tests against an isolated PostgreSQL container.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/containeroo/echo/test/internal/docker"
)

// main propagates cancellation to test processes and preserves their exit status.
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()

	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "reliability:", err)

		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() > 0 {
			os.Exit(exit.ExitCode())
		}

		os.Exit(1)
	}
}

// run honors a CI-supplied database or provisions a disposable local one.
func run(ctx context.Context, args []string) (err error) {
	url := os.Getenv("ECHO_TEST_DATABASE_URL")

	if url == "" {
		directory, err := os.MkdirTemp("", "echo-reliability.")
		if err != nil {
			return err
		}

		container := filepath.Base(directory)
		defer func() {
			cleanup, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			_ = docker.Run(cleanup, nil, nil, io.Discard, io.Discard, "rm", "-fv", container)
			_ = os.RemoveAll(directory)
		}()

		url, err = startDatabase(ctx, container)
		if err != nil {
			return err
		}

		// Keep the generated database address in the outer scope for the test command.
		return test(ctx, url, args)
	}
	return test(ctx, url, args)
}

// startDatabase starts PostgreSQL with a dynamically published loopback port.
func startDatabase(ctx context.Context, container string) (string, error) {
	fmt.Printf("Starting disposable PostgreSQL: %s\n", container)
	args := []string{
		"run",
		"--detach",
		"--rm",
		"--name", container,
		"--publish", "127.0.0.1::5432",
		"--env", "POSTGRES_PASSWORD=test",
		"postgres:19",
	}
	if err := docker.Run(ctx, nil, nil, io.Discard, os.Stderr, args...); err != nil {
		return "", err
	}

	if err := docker.WaitPostgres(ctx, container, "postgres", "postgres"); err != nil {
		_ = docker.Stream(context.Background(), "logs", container)
		return "", fmt.Errorf("disposable PostgreSQL did not become ready: %w", err)
	}

	address, err := docker.PublishedAddress(ctx, container, 5432)
	if err != nil {
		return "", err
	}

	fmt.Println("PostgreSQL ready on", address)

	return "postgres://postgres:test@" + address + "/postgres?sslmode=disable", nil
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
