package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/test/internal/fixture"
	"github.com/containeroo/echo/test/internal/stack"
)

const (
	// demoTimeout defines the demo timeout.
	demoTimeout = 90 * time.Second
)

// DemoUp builds, seeds and retains an independent Compose environment.
func DemoUp(ctx context.Context, path string, options fixture.Options, receiverURL string) (err error) {
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		return errors.New("demo state already exists; run make seed-down first")
	}

	ports, err := os.MkdirTemp("", "echo-demo-ports-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(ports) // nolint:errcheck

	image, err := buildImages(ctx)
	if err != nil {
		return err
	}

	defer func() {
		if err != nil {
			err = errors.Join(err, cleanupDemo(path, image))
		}
	}()

	state, err := start(ctx, path, image, ports, "local", true)
	if err != nil {
		return err
	}

	if err := seed(ctx, state, options, receiverURL, true); err != nil {
		return err
	}

	fmt.Printf("Demo Echo: %s/\nIngestion: %s/\nRemove with make seed-down.\n", state.Origin, state.IngestionOrigin)

	return nil
}

// cleanupDemo removes only the resources allocated by this particular invocation.
func cleanupDemo(path, image string) error {
	ctx, cancel := context.WithTimeout(context.Background(), demoTimeout)
	defer cancel()

	state, err := stack.Load(path)
	if err == nil && state.Image == image {
		if err := state.Stop(ctx, path); err != nil {
			return err
		}
	}

	// Another invocation may have acquired the state file before our exclusive save.
	// Its running stack is not ours to remove.
	return RemoveImage(ctx, image)
}

// seed opens the isolated loopback database and imports the common resource profile.
func seed(ctx context.Context, state stack.State, options fixture.Options, receiverURL string, bootstrap bool) error {
	if !options.Profile.Valid() {
		return fmt.Errorf("unknown seed profile %q", options.Profile)
	}

	if state.DatabasePort < 1 || state.DatabasePort > 65535 {
		return errors.New("invalid test database port")
	}

	store, err := fixture.Open(ctx, state.DatabasePort, state.Env["SCREENSHOT_ENCRYPTION_KEY"])
	if err != nil {
		return err
	}
	defer store.Close()

	if bootstrap {
		if err := fixture.EnsureAdministrator(ctx, store, os.Stdout); err != nil {
			return err
		}
	}

	receiver := signal.ReceiverSettings{
		URL:    "http://127.0.0.1:8081/healthz",
		Method: "GET",
	}
	if receiverURL != "" {
		receiver.URL = receiverURL
		receiver.Method = "POST"
	}

	options.Receiver = receiver

	_, err = fixture.Seed(ctx, store, options)

	return err
}
