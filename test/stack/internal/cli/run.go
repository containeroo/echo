package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/containeroo/tinyflags"
)

// Run parses the selected command before acquiring any resources.
func Run(ctx context.Context, args []string, stderr io.Writer) error {
	runner, err := commands().ParseRunner(args)
	if err != nil {
		if tinyflags.IsHelpRequested(err) {
			_, err := fmt.Fprint(os.Stdout, err)
			return err
		}

		return err
	}

	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if err := runner.Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "test stack:", err)
		return err
	}

	return nil
}
