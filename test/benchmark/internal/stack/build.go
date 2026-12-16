package stack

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

// Build builds the current host measurement binary and isolated images under the checkout guard.
func (h *Stack) Build(ctx context.Context) error {
	fmt.Println("Building benchmark client and current Echo source")

	command := exec.CommandContext(ctx, "go",
		"build",
		"-o", filepath.Join(h.workDir, "echo-benchmark"),
		"./test/benchmark/cmd/runner",
	)
	command.Stdout, command.Stderr = os.Stdout, os.Stderr

	if err := command.Run(); err != nil {
		return err
	}

	args := []string{"build"}
	if h.settings.Profile != "off" {
		args = append(args, "--file", "test/profile/Dockerfile")

		token, err := credential(ctx, "-hex", "32")
		if err != nil {
			return err
		}

		h.ProfileToken = token
	}

	if err := docker.Stream(ctx, append(args, "--tag", h.image, ".")...); err != nil {
		return err
	}

	if h.settings.Location == "docker" {
		if err := docker.Stream(ctx, "build", "--file", "test/benchmark/Dockerfile", "--tag", h.ClientImage, "."); err != nil {
			return err
		}
	}

	return docker.Run(ctx, nil, nil, io.Discard, os.Stderr, "network", "create", h.Name)
}

// credential obtains disposable credentials without logging their contents.
func credential(ctx context.Context, args ...string) (string, error) {
	data, err := exec.CommandContext(ctx, "openssl", append([]string{"rand"}, args...)...).Output()
	return strings.TrimSpace(string(data)), err
}
