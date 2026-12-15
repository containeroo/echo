// Command profile runs Echo with an optional private runtime profiler.
package main

import (
	"context"
	"os"

	"github.com/containeroo/echo/test/profile/internal/app"
)

// Version is injected by the build.
var Version = "dev"

// main runs Echo with profiling enabled when configured.
func main() {
	if err := app.Run(context.Background(), os.Args[1:], Version, os.Stdout, os.Stderr); err != nil {
		os.Exit(1)
	}
}
