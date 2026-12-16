package app

import (
	"context"
	"os"

	"github.com/containeroo/echo/test/internal/fixture"
	"github.com/containeroo/echo/test/internal/stack"
)

// Logs prints recent Compose logs to stderr.
func Logs(ctx context.Context, path string) error {
	state, err := stack.Load(path)
	if err != nil {
		return err
	}

	return state.Compose(ctx, os.Stderr, "logs", "--no-color", "--tail=100")
}

// ExecuteSQL loads the stack before invoking its database client.
func ExecuteSQL(ctx context.Context, path, statement string) error {
	state, err := stack.Load(path)
	if err != nil {
		return err
	}

	return state.SQL(ctx, statement)
}

// SeedStack imports example resources without bootstrapping a browser test account.
func SeedStack(ctx context.Context, path string, options fixture.Options) error {
	state, err := stack.Load(path)
	if err != nil {
		return err
	}

	return seed(ctx, state, options, "", false)
}
