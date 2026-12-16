package fixture

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/postgres"
	"github.com/containeroo/echo/internal/signal"
)

// Open connects only to a loopback development PostgreSQL database with the known test credentials.
func Open(ctx context.Context, port int, key string) (*postgres.Store, error) {
	if port < 1 || port > 65535 {
		return nil, errors.New("invalid development database port")
	}

	catalog, err := icon.Load("")
	if err != nil {
		return nil, err
	}

	url := fmt.Sprintf("postgres://echo:echo@127.0.0.1:%d/echo?sslmode=disable", port)
	return postgres.Open(ctx, url, key, 4, 0, slog.Default(), catalog, maintenance.DefaultPolicy(), signal.DefaultRetryPolicy())
}
