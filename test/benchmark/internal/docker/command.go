package docker

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

// CommandTimeout bounds diagnostic Docker commands.
const CommandTimeout = 15 * time.Second

// Output executes one bounded diagnostic command against the disposable fixture.
func Output(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, CommandTimeout)
	defer cancel()

	output, err := exec.CommandContext(ctx, "docker", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("docker %s diagnostics: %w", args[0], err)
	}

	return output, nil
}
