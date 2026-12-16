package harness

import (
	"context"
	"errors"
	"os/exec"
)

// ExitCode preserves an external load or SQL failure's exit status.
func ExitCode(err error) int {
	var process *exec.ExitError
	if errors.As(err, &process) && process.ExitCode() > 0 {
		return process.ExitCode()
	}
	if errors.Is(err, context.Canceled) {
		return 130
	}

	return 1
}
