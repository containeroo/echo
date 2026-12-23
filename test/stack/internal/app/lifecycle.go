// Package app manages test stack lifecycle and fixture operations.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/containeroo/echo/test/internal/stack"
)

const (
	// lifecycleTimeout defines the lifecycle timeout.
	lifecycleTimeout = 90 * time.Second
)

// Up starts a stack with persisted cleanup state and emits only JSON on stdout.
func Up(ctx context.Context, path, image, ports, mode string, registration bool) error {
	state, err := start(ctx, path, image, ports, mode, registration)
	if err != nil {
		return err
	}

	return json.NewEncoder(os.Stdout).Encode(state)
}

// start persists ownership before provisioning and rolls back failed starts.
func start(ctx context.Context, path, image, ports, mode string, registration bool) (stack.State, error) {
	state, err := stack.New(image, ports, mode, registration)
	if err != nil {
		return state, err
	}

	if err := state.Save(path); err != nil {
		if state.RealmDir != "" {
			_ = os.RemoveAll(state.RealmDir)
		}
		return state, err
	}

	err = state.Start(ctx)
	if err == nil {
		err = state.Persist(path)
	}

	if err != nil {
		return state, errors.Join(err, cleanupFailedStart(state, path))
	}

	return state, nil
}

// cleanupFailedStart collects bounded diagnostics and then removes the partial stack.
func cleanupFailedStart(state stack.State, path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), lifecycleTimeout)
	defer cancel()

	_ = state.Compose(ctx, os.Stderr, "logs", "--no-color", "--tail=100")
	return state.Stop(ctx, path)
}

// Down removes the selected stack, and its image only for an isolated demo.
func Down(ctx context.Context, path string, remove bool) error {
	state, err := stack.Load(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}

	if err := state.Stop(ctx, path); err != nil {
		return err
	}

	if remove {
		return RemoveImage(ctx, state.Image)
	}

	return nil
}
