package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/containeroo/echo/test/internal/docker"
)

// testDisposableDatabase owns the local database until the test process exits.
func testDisposableDatabase(ctx context.Context, args []string) error {
	directory, err := os.MkdirTemp("", "echo-reliability.")
	if err != nil {
		return err
	}

	container := filepath.Base(directory)
	defer cleanupDatabase(container, directory)

	url, err := startDatabase(ctx, container)
	if err != nil {
		return err
	}

	return test(ctx, url, args)
}

// cleanupDatabase uses a fresh context so interruption cannot prevent container removal.
func cleanupDatabase(container, directory string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	_ = docker.Run(ctx, nil, nil, io.Discard, io.Discard, "rm", "-fv", container)
	_ = os.RemoveAll(directory)
}

// startDatabase starts PostgreSQL with a dynamically published loopback port.
func startDatabase(ctx context.Context, container string) (string, error) {
	fmt.Printf("Starting disposable PostgreSQL: %s\n", container)
	args := []string{
		"run",
		"--detach",
		"--rm",
		"--name", container,
		"--publish", "127.0.0.1::5432",
		"--env", "POSTGRES_PASSWORD=test",
		"postgres:19",
	}

	if err := docker.Run(ctx, nil, nil, io.Discard, os.Stderr, args...); err != nil {
		return "", err
	}

	if err := docker.WaitPostgres(ctx, container, "postgres", "postgres"); err != nil {
		logCtx, cancel := context.WithTimeout(context.Background(), docker.CommandTimeout)
		defer cancel()
		_ = docker.Stream(logCtx, "logs", container)
		return "", fmt.Errorf("disposable PostgreSQL did not become ready: %w", err)
	}

	address, err := docker.PublishedAddress(ctx, container, 5432)
	if err != nil {
		return "", err
	}

	fmt.Println("PostgreSQL ready on", address)

	return "postgres://postgres:test@" + address + "/postgres?sslmode=disable", nil
}
