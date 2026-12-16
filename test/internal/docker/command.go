// Package docker contains shared, context-aware Docker command helpers for test tooling.
package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

// CommandTimeout bounds short diagnostic Docker commands.
const CommandTimeout = 15 * time.Second

// Run executes Docker with explicit environment and stream handling.
func Run(ctx context.Context, env []string, input io.Reader, output, diagnostics io.Writer, args ...string) error {
	if len(args) == 0 {
		return errors.New("missing Docker command")
	}

	command := exec.CommandContext(ctx, "docker", args...)
	command.Env = env
	command.Stdin = input
	command.Stdout = output
	command.Stderr = diagnostics

	if err := command.Run(); err != nil {
		return fmt.Errorf("docker %s: %w", args[0], err)
	}

	return nil
}

// Output executes one bounded diagnostic command against a disposable fixture.
func Output(ctx context.Context, args ...string) ([]byte, error) {
	if len(args) == 0 {
		return nil, errors.New("missing Docker command")
	}

	ctx, cancel := context.WithTimeout(ctx, CommandTimeout)
	defer cancel()

	command := exec.CommandContext(ctx, "docker", args...)

	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("docker %s diagnostics: %w", args[0], err)
	}

	return output, nil
}

// Stream runs a potentially long Docker operation using the caller's context.
func Stream(ctx context.Context, args ...string) error {
	return Run(ctx, nil, nil, os.Stderr, os.Stderr, args...)
}

// Wait retries a readiness probe until successful or cancelled.
func Wait(ctx context.Context, interval time.Duration, probe func(context.Context) bool) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		if probe(ctx) {
			return nil
		}

		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
