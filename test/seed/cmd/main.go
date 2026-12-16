// Command seed runs the seed tooling.
package main

import (
	"context"
	"os"

	"github.com/containeroo/echo/test/seed/internal/app"
)

// main runs the local-only seed command and reports failures.
func main() {
	if err := app.Run(context.Background(), os.Args[1:], os.Stderr); err != nil {
		os.Exit(1)
	}
}
