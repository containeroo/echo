package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/containeroo/echo/test/internal/docker"
)

// buildVerified records the source revision and rejects changes during compilation.
func (h *harness) buildVerified(ctx context.Context) error {
	before, err := captureSource(ctx)
	if err != nil {
		return fmt.Errorf("unable to capture checkout state before building benchmark binaries: %w", err)
	}

	h.revision = before.revision

	if before.dirty {
		h.revision += "-dirty"
	}

	h.progress("Starting: " + h.output)

	if err := h.build(ctx); err != nil {
		return err
	}

	after, err := captureSource(ctx)
	if err != nil {
		return fmt.Errorf("unable to capture checkout state after building benchmark binaries: %w", err)
	}

	return compareSource(before, after)
}

// build builds the current host measurement binary and isolated images under the checkout guard.
func (h *harness) build(ctx context.Context) error {
	fmt.Println("Building benchmark client and current Echo source")

	command := exec.CommandContext(ctx, "go",
		"build",
		"-o", filepath.Join(h.workdir, "echo-benchmark"),
		"./test/benchmark/cmd",
	)
	command.Stdout, command.Stderr = os.Stdout, os.Stderr

	if err := command.Run(); err != nil {
		return err
	}

	args := []string{"build"}
	if h.profile != "off" {
		args = append(args, "--file", "test/profile/Dockerfile")

		token, err := credential(ctx, "-hex", "32")
		if err != nil {
			return err
		}

		h.profileToken = token
	}

	if err := docker.Stream(ctx, append(args, "--tag", h.image, ".")...); err != nil {
		return err
	}

	if h.location == "docker" {
		if err := docker.Stream(ctx, "build", "--file", "test/benchmark/Dockerfile", "--tag", h.clientImage, "."); err != nil {
			return err
		}
	}

	return docker.Run(ctx, nil, nil, io.Discard, os.Stderr, "network", "create", h.name)
}

// credential obtains disposable credentials without logging their contents.
func credential(ctx context.Context, args ...string) (string, error) {
	data, err := exec.CommandContext(ctx, "openssl", append([]string{"rand"}, args...)...).Output()
	return strings.TrimSpace(string(data)), err
}
