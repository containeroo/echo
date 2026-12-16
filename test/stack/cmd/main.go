// Command stack manages disposable test stacks and shared seed profiles.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/containeroo/echo/test/internal/fixture"
	"github.com/containeroo/echo/test/internal/stack"
)

// main propagates interruption to Docker and allows cleanup to finish.
func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "test stack:", err)
		os.Exit(1)
	}
}

// run dispatches the small subprocess protocol used by Make and Playwright.
func run(ctx context.Context, args []string) error {
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if len(args) == 0 {
		return errors.New("expected build, image-rm, up, down, logs, sql, seed, demo-up or demo-down")
	}

	switch args[0] {
	case "build":
		if len(args) == 1 {
			return build(ctx, os.Stdout)
		}
	case "image-rm":
		if len(args) == 2 {
			return removeImage(ctx, args[1])
		}
	case "up":
		if len(args) == 6 && (args[5] == "true" || args[5] == "false") {
			return up(ctx, args[1], args[2], args[3], args[4], args[5] == "true")
		}
	case "down", "demo-down":
		if len(args) == 2 {
			return down(ctx, args[1], args[0] == "demo-down")
		}
	case "demo-up":
		if len(args) == 2 {
			return demoUp(ctx, args[1])
		}
	default:
		return operate(ctx, args)
	}

	return errors.New("invalid test stack arguments")
}

// operate runs fixture or diagnostic operations within a previously created stack.
func operate(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New("missing stack state file")
	}

	state, err := stack.Load(args[1])
	if err != nil {
		return err
	}

	switch args[0] {
	case "logs":
		return state.Compose(ctx, os.Stderr, "logs", "--no-color", "--tail=100")
	case "sql":
		if len(args) == 3 {
			return state.SQL(ctx, args[2])
		}
	case "seed":
		if len(args) == 3 {
			return seed(ctx, state, fixture.Options{Profile: fixture.Profile(args[2]), Seed: 1}, "", false)
		}
	}

	return errors.New("invalid test stack operation")
}
