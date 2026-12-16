// Command echo-benchmark measures and compares verified Echo benchmark runs.
package main

import (
	"context"
	"os"

	cli "github.com/containeroo/echo/test/benchmark/internal/cli/runner"
)

// Version identifies the benchmark build.
var Version = "dev"

// main executes the benchmark CLI.
func main() {
	if err := cli.Run(context.Background(), os.Args[1:], Version, os.Stdin, os.Stdout, os.Stderr); err != nil {
		os.Exit(1)
	}
}
