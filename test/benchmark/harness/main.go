// Command harness provisions a disposable benchmark stack, then runs the existing verified load generator.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// main validates settings before allocating resources and preserves child exit codes.
func main() {
	s, err := loadSettings()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	if err := run(context.Background(), s); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(exitCode(err))
	}
}

// exitCode preserves an external load or SQL failure's exit status.
func exitCode(err error) int {
	var process *exec.ExitError
	if errors.As(err, &process) && process.ExitCode() > 0 {
		return process.ExitCode()
	}
	if errors.Is(err, context.Canceled) {
		return 130
	}
	return 1
}
