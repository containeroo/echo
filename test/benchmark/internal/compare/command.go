// Package compare compares verified benchmark reports.
package compare

import (
	"fmt"
	"io"

	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/test/benchmark/internal/cli"
	"github.com/containeroo/echo/test/benchmark/internal/report"
)

// Run parses comparison flags and prints differences between verified reports.
func Run(args []string, version string, stdout, stderr io.Writer) error {
	config, err := cli.ParseCompare(args, version)
	if err != nil {
		if tinyflags.IsHelpRequested(err) || tinyflags.IsVersionRequested(err) {
			_, err := fmt.Fprint(stdout, err.Error())
			return err
		}
		_, _ = fmt.Fprintln(stderr, err)
		return err
	}

	baseline, err := report.Read(config.Baseline)
	if err != nil {
		err = fmt.Errorf("baseline: %w", err)
		_, _ = fmt.Fprintln(stderr, err)
		return err
	}
	candidate, err := report.Read(config.Candidate)
	if err != nil {
		err = fmt.Errorf("candidate: %w", err)
		_, _ = fmt.Fprintln(stderr, err)
		return err
	}
	if err := Compare(stdout, baseline, candidate); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return err
	}
	return nil
}
