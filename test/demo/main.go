// Command demo seeds the local development PostgreSQL database without a running Echo server.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/containeroo/appkit/auth/local"
	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/postgres"
	"github.com/containeroo/echo/internal/signal"
)

// main runs the local-only seed command and reports failures.
func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

// run opens the development database, bootstraps a fresh account and installs the example fixture.
func run(ctx context.Context) error {
	port, err := localPort("DEMO_POSTGRES_PORT")
	if err != nil {
		return err
	}

	receiver, err := demoReceiver()
	if err != nil {
		return err
	}

	catalog, err := icon.Load("")
	if err != nil {
		return err
	}

	// Never accept an arbitrary database URL or deployment-specific database credentials.
	databaseURL := fmt.Sprintf("postgres://echo:echo@127.0.0.1:%d/echo?sslmode=disable", port)
	store, err := postgres.Open(ctx, databaseURL, os.Getenv("DEMO_ENCRYPTION_KEY"), 4, 0,
		slog.Default(), catalog, maintenance.DefaultPolicy(), signal.DefaultRetryPolicy())
	if err != nil {
		return err
	}
	defer store.Close()

	if err := ensureAdministrator(ctx, store, os.Stdout); err != nil {
		return err
	}

	created, err := store.SeedDemo(ctx, receiver.URL, receiver.Method)
	if err != nil {
		return err
	}

	if created {
		fmt.Println("Development database seeded with example signals, receivers and history.")
	}

	if !created {
		fmt.Println("Demo fixture already exists; no resources or history changed.")
	}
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
	settings := signal.ReceiverSettings{URL: os.Getenv("DEMO_RECEIVER_URL"), Method: "POST"}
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

// administratorStore exposes only the bootstrap operations needed by the seed command.
type administratorStore interface {
	// SetupRequired reports whether the account directory is empty.
	SetupRequired(context.Context) (bool, error)
	// CreateInitialAdministrator persists the first local account and its password hash.
	CreateInitialAdministrator(context.Context, string, string) error
}

// ensureAdministrator creates and prints a random password only when the database is uninitialized.
func ensureAdministrator(ctx context.Context, store administratorStore, output io.Writer) error {
	required, err := store.SetupRequired(ctx)
	if err != nil {
		return err
	}
	if !required {
		fmt.Fprintln(output, "Existing accounts preserved; use your usual login.") // nolint:errcheck
		return nil
	}

	password, err := randomPassword()
	if err != nil {
		return err
	}

	if err := accounts.ValidateCredentials("admin", password); err != nil {
		return err
	}

	hash, err := local.HashPassword(password)
	if err != nil {
		return err
	}

	if err := store.CreateInitialAdministrator(ctx, "admin", hash); err != nil {
		return err
	}

	fmt.Fprintf(output, "Created local administrator\nUsername: admin\nPassword: %s\n", password) // nolint:errcheck

	return nil
}

// randomPassword generates a short URL-safe password with 96 bits of entropy.
func randomPassword() (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}
