package harness

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/harness"
	"github.com/containeroo/echo/test/benchmark/internal/suite"
)

// RunHarness dispatches the requested fixture or report command.
func RunHarness(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	root := tinyflags.NewCommand("echo-benchmark-harness", tinyflags.ContinueOnError).
		RequireCommand()

	registerRun(root)
	registerIngestion(root, stdout)
	registerSummary(root, stdout)

	runner, err := root.ParseRunner(args)
	if err != nil {
		switch {
		case tinyflags.IsHelpRequested(err), tinyflags.IsVersionRequested(err):
			_, err := fmt.Fprint(stdout, err.Error())
			return err
		case tinyflags.IsCommandRequired(err):
			help, _ := tinyflags.HelpText(err)
			_, _ = fmt.Fprint(stderr, help)
		default:
			_, _ = fmt.Fprintln(stderr, err)
		}
		return err
	}

	if err := runner.Run(ctx); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return err
	}

	return nil
}

// registerRun provisions and measures one isolated stack.
func registerRun(root *tinyflags.Command) {
	command := root.Command("run", "Measure a single benchmark configuration")
	var settings config.Harness
	registerSettings(command.FlagSet, &settings, os.Getenv)

	command.RunFunc(func(ctx context.Context) error {
		return harness.Run(ctx, settings)
	})
}

// registerIngestion repeats the full profile sequence under one workload.
func registerIngestion(root *tinyflags.Command, out io.Writer) {
	command := root.Command("ingestion", "Compare six ingestion configurations")
	var settings config.Harness
	registerSettings(command.FlagSet, &settings, os.Getenv)

	repeats := command.Int("repeats", 1, "Number of complete ingestion sweeps").
		Section("Workload").
		Validate(tinyflags.Between(1, suite.MaxRepeats)).
		Value()

	command.RunFunc(func(ctx context.Context) error {
		return suite.Run(ctx, out, settings, *repeats, harness.Run)
	})
}

// registerSummary compares stored reports without provisioning a stack.
func registerSummary(root *tinyflags.Command, out io.Writer) {
	command := root.Command("summary", "Compare verified JSON reports")
	command.EnvPrefix("BENCH")
	command.NoPositional()

	dir := command.String("results-dir", "test/benchmark/results", "Directory containing reports").
		Value()
	reports := command.String("reports", "", "Space-separated report filenames or patterns").
		Value()

	command.RunFunc(func(context.Context) error {
		return suite.Summary(out, *dir, *reports)
	})
}
