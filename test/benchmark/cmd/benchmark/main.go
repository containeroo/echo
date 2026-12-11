// Command benchmark measures committed HTTP ping throughput against a disposable Echo instance.
package main

import (
	"context"
	"os"

	"github.com/containeroo/echo/test/benchmark/internal/app"
)

// Version identifies the benchmark build.
var Version = "dev"

// main runs the benchmark and exits unsuccessfully on errors.
func main() {
	if err := app.Run(context.Background(), os.Args[1:], Version, os.Stdout, os.Stderr); err != nil {
		os.Exit(1)
	}
}
