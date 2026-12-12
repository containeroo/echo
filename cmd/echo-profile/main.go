// Command echo-profile runs Echo with an isolated profiler for disposable benchmarks only.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"

	"github.com/containeroo/echo/internal/app"
	"github.com/containeroo/echo/internal/profiling"
	"github.com/containeroo/echo/web"
)

// Version is injected by the fixture build.
var Version = "dev"

// main starts the benchmark executable and reports startup or application failures.
func main() {
	if err := run(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run keeps the profiling listener separate from both application HTTP services.
func run() error {
	mode := profiling.Mode(os.Getenv("ECHO_BENCHMARK_PROFILE_MODE"))
	token := os.Getenv("ECHO_BENCHMARK_PROFILE_TOKEN")
	if mode != "" || token != "" {
		server, err := profiling.Start(net.JoinHostPort("", strconv.Itoa(profiling.Port)), mode, token)
		if err != nil {
			return err
		}
		defer func() { _ = server.Close() }()
	}
	return app.Run(context.Background(), os.Args[1:], web.Assets, Version, os.Stdout, os.Stderr)
}
