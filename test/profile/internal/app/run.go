// Package app runs Echo with an optional private runtime profiler.
package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"time"

	echo "github.com/containeroo/echo/internal/app"
	"github.com/containeroo/echo/test/internal/profile/protocol"
	"github.com/containeroo/echo/test/profile/internal/cli"
	"github.com/containeroo/echo/test/profile/internal/server"
	"github.com/containeroo/echo/web"

	"github.com/containeroo/httpkit/grace"
	"golang.org/x/sync/errgroup"
)

// Run coordinates Echo and its optional profiling listener in the same process.
func Run(ctx context.Context, args []string, version string, stdout, stderr io.Writer) error {
	flags, err := cli.Parse()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return err
	}

	if flags.Mode == "" {
		return echo.Run(ctx, args, web.Assets, version, stdout, stderr)
	}

	ctx, stop := grace.SignalContext(ctx)
	defer stop()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Activate only the optional runtime sampler needed for this run.
	switch flags.Mode {
	case protocol.ModeMutex:
		runtime.SetMutexProfileFraction(protocol.MutexFraction)
	case protocol.ModeBlock:
		runtime.SetBlockProfileRate(protocol.BlockRate)
	}

	listener := &http.Server{
		Addr:              flags.Address.String(),
		Handler:           server.Handler(flags.Mode, flags.Token),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      protocol.MaxDuration + 15*time.Second,
		IdleTimeout:       5 * time.Second,
		MaxHeaderBytes:    8192,
	}

	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error {
		defer cancel()

		if err := grace.RunServer(groupCtx, listener, nil); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return err
		}

		return nil
	})
	group.Go(func() error {
		defer cancel()
		return echo.Run(groupCtx, args, web.Assets, version, stdout, stderr)
	})

	return group.Wait()
}
