package stack

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/containeroo/echo/test/benchmark/internal/config"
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

	var dockerfile string
	if h.settings.Profile != config.ProfileOff {
		dockerfile = "test/profile/Dockerfile"

		token, err := credential(ctx, "-hex", "32")
		if err != nil {
			return err
		}

		h.ProfileToken = token
	}

	if err := buildImage(ctx, h.image, dockerfile); err != nil {
		return err
	}

	if h.settings.Location == config.ClientDocker {
		if err := buildImage(ctx, h.ClientImage, "test/benchmark/Dockerfile"); err != nil {
			return err
		}
	}

	return docker.Run(ctx, nil, nil, io.Discard, os.Stderr, "network", "create", h.Name)
}

// buildImage uses the repository root as the build context for each fixture image.
func buildImage(ctx context.Context, image, dockerfile string) error {
	args := []string{"build"}
	if dockerfile != "" {
		args = append(args, "--file", dockerfile)
	}

	args = append(args, "--tag", image, ".")
	return docker.Stream(ctx, args...)
}

// credential obtains disposable credentials without logging their contents.
func credential(ctx context.Context, args ...string) (string, error) {
	data, err := exec.CommandContext(ctx, "openssl", append([]string{"rand"}, args...)...).Output()
	return strings.TrimSpace(string(data)), err
}
