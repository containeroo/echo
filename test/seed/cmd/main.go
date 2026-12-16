// Command seed seeds the local development PostgreSQL database without a running Echo server.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	ossignal "os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/test/internal/fixture"
)

// main runs the local-only seed command and reports failures.
func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

// run opens the development database, bootstraps a fresh account and installs the example fixture.
func run(ctx context.Context) error {
	ctx, stop := ossignal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	options, err := fixture.EnvironmentOptions()
	if err != nil {
		return err
	}

	port, err := localPort("DEMO_POSTGRES_PORT")
	if err != nil {
		return err
	}

	receiver, err := demoReceiver()
	if err != nil {
		return err
	}

	options.GroupPrefix = "Demo "
	options.Receiver = receiver

	store, err := fixture.Open(ctx, port, os.Getenv("DEMO_ENCRYPTION_KEY"))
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

// localPort validates the explicit loopback port supplied by the Makefile.
func localPort(name string) (int, error) {
	port, err := strconv.Atoi(os.Getenv(name))
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("invalid %s; run make seed", name)
	}

	return port, nil
}

// demoReceiver validates the sample webhook with the normal notification validator.
func demoReceiver() (signal.ReceiverSettings, error) {
	settings := signal.ReceiverSettings{
		URL:    os.Getenv("DEMO_RECEIVER_URL"),
		Method: "POST",
	}

	if settings.URL == "" {
		port, err := localPort("DEMO_MANAGEMENT_PORT")
		if err != nil {
			return settings, err
		}

		settings.URL = fmt.Sprintf("http://127.0.0.1:%d/healthz", port)
		settings.Method = "GET"
	}

	if err := notification.Validate(signal.Receiver{Kind: signal.ReceiverWebhook, Settings: settings}); err != nil {
		return settings, errors.New("invalid demo receiver URL or settings")
	}

	return settings, nil
}
