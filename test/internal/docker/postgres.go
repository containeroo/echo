package docker

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	// postgresStartupTimeout defines the postgres startup timeout.
	postgresStartupTimeout = 60 * time.Second
)

// WaitPostgres waits for TCP readiness, not the temporary Unix-socket initialization server.
func WaitPostgres(ctx context.Context, container, user, database string) error {
	ctx, cancel := context.WithTimeout(ctx, postgresStartupTimeout)
	defer cancel()

	args := []string{
		"exec", container,
		"pg_isready",
		"-q",
		"-h", "127.0.0.1",
		"-U", user,
		"-d", database,
	}

	return Wait(ctx, time.Second, func(ctx context.Context) bool {
		return Run(ctx, nil, nil, io.Discard, io.Discard, args...) == nil
	})
}

// PublishedAddress returns a validated IPv4 loopback Docker port mapping.
func PublishedAddress(ctx context.Context, container string, port int) (string, error) {
	output, err := Output(ctx, "port", container, fmt.Sprintf("%d/tcp", port))
	if err != nil {
		return "", err
	}

	address := strings.TrimSpace(string(output))

	host, value, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		return "", fmt.Errorf("invalid loopback mapping for container port %d", port)
	}

	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("invalid published port %d", port)
	}

	return address, nil
}

// SQL runs psql with error-stop enabled in a disposable container.
func SQL(ctx context.Context, container, user, database string, input io.Reader, output io.Writer, args ...string) error {
	command := []string{"exec"}
	if input != nil {
		command = append(command, "-i")
	}
	command = append(command,
		container,
		"psql",
		"-X",
		"-q",
		"-v", "ON_ERROR_STOP=1",
		"-U", user,
		"-d", database,
	)
	return Run(ctx, nil, input, output, os.Stderr, append(command, args...)...)
}
