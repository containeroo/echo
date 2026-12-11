// Package app runs the benchmark command.
package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/test/benchmark/internal/benchmark"
	"github.com/containeroo/echo/test/benchmark/internal/cli"
)

// Run parses flags, handles interruption and executes the benchmark.
func Run(ctx context.Context, args []string, version string, stdout, stderr io.Writer) error {
	config, err := cli.Parse(args, version)
	if err != nil {
		if tinyflags.IsHelpRequested(err) || tinyflags.IsVersionRequested(err) {
			_, err := fmt.Fprint(stdout, err.Error())
			return err
		}
		_, _ = fmt.Fprintln(stderr, err)
		return err
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := benchmark.Run(ctx, config, stdout); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return err
	}
	return nil
}
