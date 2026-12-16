package harness

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/containeroo/echo/test/benchmark/internal/harness"

	"github.com/containeroo/tinyflags"
)

// RunHarness parses settings and reports the harness exit status.
func RunHarness(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	s, err := parseSettings(args, os.Getenv)
	if err != nil {
		switch {
		case tinyflags.IsHelpRequested(err), tinyflags.IsVersionRequested(err):
			_, err := fmt.Fprint(stdout, err.Error())
			return err
		default:
			_, _ = fmt.Fprintln(stderr, err)
			return err
		}
	}

	if err := harness.Run(ctx, s); err != nil {
		fmt.Fprintln(stderr, err) // nolint:errcheck
		return err
	}

	return nil
}
