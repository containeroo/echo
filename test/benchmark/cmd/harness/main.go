// Command harness provisions and measures an isolated benchmark stack.
package main

import (
	"context"
	"errors"
	"os"
	"os/exec"

	cli "github.com/containeroo/echo/test/benchmark/internal/cli/harness"
)

// main runs the benchmark harness and preserves its exit status.
func main() {
	if err := cli.RunHarness(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			os.Exit(exit.ExitCode())
		}
		os.Exit(1)
	}
}
