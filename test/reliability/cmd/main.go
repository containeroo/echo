// Command reliability runs the reliability tooling.
package main

import (
	"context"
	"errors"
	"os"
	"os/exec"

	"github.com/containeroo/echo/test/reliability/internal/app"
)

// main propagates cancellation to test processes and preserves their exit status.
func main() {
	if err := app.Run(context.Background(), os.Args[1:], os.Stderr); err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			os.Exit(exit.ExitCode())
		}
		os.Exit(1)
	}
}
