// Package app populates a local development database with example resources.
package app

import (
	"context"
	"fmt"
	"io"
	"os"
	ossignal "os/signal"
	"syscall"
	"time"

	"github.com/containeroo/echo/test/internal/fixture"
	"github.com/containeroo/echo/test/seed/internal/cli"

	"github.com/containeroo/tinyflags"
)

const (
	// seedTimeout defines the seed timeout.
	seedTimeout = 5 * time.Minute
)

// Run parses the local seed configuration before opening the database.
func Run(ctx context.Context, args []string, stderr io.Writer) error {
	config, err := cli.Parse(args)
	if err != nil {
		if tinyflags.IsHelpRequested(err) {
			_, err := fmt.Fprint(os.Stdout, err)
			return err
		}

		return err
	}

	if err := seed(ctx, config); err != nil {
		fmt.Fprintln(stderr, "seed:", err) // nolint:errcheck
		return err
	}

	return nil
}

// seed opens the configured local database and installs the selected fixture.
func seed(ctx context.Context, config cli.Flags) error {
	ctx, stop := ossignal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	ctx, cancel := context.WithTimeout(ctx, seedTimeout)
	defer cancel()

	options := config.Options
	options.GroupPrefix = "Demo "
	options.Receiver = config.Receiver

	store, err := fixture.Open(ctx, config.PostgresPort, config.EncryptionKey)
	if err != nil {
		return err
	}
	defer store.Close()

	if err := fixture.EnsureAdministrator(ctx, store, os.Stdout); err != nil {
		return err
	}

	created, err := fixture.Seed(ctx, store, options)
	if err != nil {
		return err
	}

	message := "Demo fixture already exists; no resources or history changed."
	if created {
		message = "Development database seeded with example signals, receivers and history."
	}

	fmt.Println(message)

	fmt.Println("Run make run to open Echo.")

	return nil
}
