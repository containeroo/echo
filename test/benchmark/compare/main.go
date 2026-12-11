// Command compare reports differences between two verified Echo benchmark runs.
package main

import (
	"fmt"
	"os"

	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/test/benchmark/internal/benchmark"
)

// Version identifies the comparison tool build.
var Version = "dev"

// main parses report paths and prints the benchmark comparison.
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run loads the requested reports and verifies that their workloads match.
func run(args []string) error {
	tf := appkitconfig.NewFlagSet("echo-benchmark-compare", "ECHO_BENCHMARK_COMPARE", Version)
	tf.NoPositional()
	var baselinePath, candidatePath string
	tf.StringVar(&baselinePath, "baseline", "", "Baseline benchmark JSON file").Required()
	tf.StringVar(&candidatePath, "candidate", "", "Candidate benchmark JSON file").Required()
	if err := tf.Parse(args); err != nil {
		if tinyflags.IsHelpRequested(err) || tinyflags.IsVersionRequested(err) {
			_, err := fmt.Fprint(os.Stdout, err.Error())
			return err
		}
		return err
	}
	baseline, err := benchmark.ReadReport(baselinePath)
	if err != nil {
		return fmt.Errorf("baseline: %w", err)
	}
	candidate, err := benchmark.ReadReport(candidatePath)
	if err != nil {
		return fmt.Errorf("candidate: %w", err)
	}
	return benchmark.Compare(os.Stdout, baseline, candidate)
}
