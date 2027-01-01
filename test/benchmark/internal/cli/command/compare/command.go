// Package compare registers the benchmark report comparison command.
package compare

import (
	"context"
	"io"

	"github.com/containeroo/tinyflags"

	benchcompare "github.com/containeroo/echo/test/benchmark/internal/compare"
)

// options identifies the two saved reports to compare.
type options struct {
	// Baseline is the baseline JSON file.
	Baseline string
	// Candidate is the candidate JSON file.
	Candidate string
}

// Register adds the comparison command and its flags to the command tree.
func Register(root *tinyflags.Command, stdout io.Writer) {
	command := root.Command("compare", "Compare two verified benchmark reports")
	config := registerFlags(command)

	command.RunFunc(func(context.Context) error {
		return benchcompare.Files(stdout, config.Baseline, config.Candidate)
	})
}

// registerFlags binds the required report paths.
func registerFlags(command *tinyflags.Command) *options {
	command.EnvPrefix("ECHO_BENCHMARK_COMPARE_")
	command.HideEnvs()
	command.Note("\nFlags can also be set using ECHO_BENCHMARK_COMPARE__<FLAG_NAME> environment variables.")
	command.NoPositional()

	config := &options{}
	command.StringVar(&config.Baseline, "baseline", "", "Baseline benchmark JSON file").
		Required()
	command.StringVar(&config.Candidate, "candidate", "", "Candidate benchmark JSON file").
		Required()

	return config
}
