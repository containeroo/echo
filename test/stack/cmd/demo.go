package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/test/internal/fixture"
	"github.com/containeroo/echo/test/internal/stack"
)

// demoUp builds, seeds and retains an independent Compose environment.
func demoUp(ctx context.Context, path string) (err error) {
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		return errors.New("demo state already exists; run make seed-down first")
	}

	options, err := fixture.EnvironmentOptions()
	if err != nil {
		return err
	}

	ports, err := os.MkdirTemp("", "echo-demo-ports-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(ports) // nolint:errcheck

	var tag bytes.Buffer
	if err := build(ctx, &tag); err != nil {
		return err
	}

	image := strings.TrimSpace(tag.String())
	defer func() {
		if err != nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			if _, statErr := os.Stat(path); statErr == nil {
				err = errors.Join(err, down(cleanup, path, true))
				return
			}
			err = errors.Join(err, removeImage(cleanup, image))
		}
	}()

	state, err := start(ctx, path, image, ports, "local", true)
	if err != nil {
		return err
	}

	if err := seed(ctx, state, options, os.Getenv("DEMO_RECEIVER_URL"), true); err != nil {
		return err
	}

	fmt.Printf("Demo Echo: %s/\nIngestion: %s/\nRemove with make seed-down.\n", state.Origin, state.IngestionOrigin)

	return nil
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

	receiver := signal.ReceiverSettings{URL: "http://127.0.0.1:8081/healthz", Method: "GET"}
	if receiverURL != "" {
		receiver.URL, receiver.Method = receiverURL, "POST"
	}

	options.Receiver = receiver
	_, err = fixture.Seed(ctx, store, options)

	return err
}
