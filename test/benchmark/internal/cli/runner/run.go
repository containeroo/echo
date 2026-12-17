// Package runner defines the benchmark command tree and dispatches individual commands.
package runner

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/test/benchmark/internal/cli/command/compare"
	"github.com/containeroo/echo/test/benchmark/internal/cli/command/load"
	"github.com/containeroo/echo/test/benchmark/internal/cli/command/run"
)

// Run parses and executes one benchmark command.
func Run(ctx context.Context, args []string, version string, stdin io.Reader, stdout, stderr io.Writer) error {
	root := tinyflags.NewCommand("echo-benchmark", tinyflags.ContinueOnError).
		RequireCommand()
	root.Version(version)
	root.EnvPrefix("ECHO_BENCHMARK_")
	root.HideEnvs()

	run.Register(root, stdout)
	compare.Register(root, stdout)
	load.Register(root, stdin, stdout)

	runner, err := root.ParseRunner(args)
	if err != nil {
		switch {
		case tinyflags.IsHelpRequested(err), tinyflags.IsVersionRequested(err):
			_, err := fmt.Fprint(stdout, err.Error())
			return err
		case tinyflags.IsCommandRequired(err):
			help, _ := tinyflags.HelpText(err)
			_, _ = fmt.Fprint(stderr, help)
			return err
		default:
			_, _ = fmt.Fprintln(stderr, err)
			return err
		}
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := runner.Run(ctx); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return err
	}

	return nil
}
