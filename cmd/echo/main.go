// Command echo runs the Echo signal monitoring service.
package main

import (
	"context"
	"os"

	"github.com/containeroo/echo/internal/app"
	"github.com/containeroo/echo/web"
)

// Version is injected by the release build.
var Version = "dev"

// main starts Echo and exits with the reported application status.
func main() {
	if err := app.Run(context.Background(), os.Args[1:], web.Assets, Version, os.Stdout, os.Stderr); err != nil {
		os.Exit(1)
	}
}
