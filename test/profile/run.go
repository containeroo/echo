// Package profile runs Echo with an optional private runtime profiler.
package profile

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/containeroo/httpkit/grace"
	"golang.org/x/sync/errgroup"

	"github.com/containeroo/echo/internal/app"
	"github.com/containeroo/echo/test/profile/protocol"
	"github.com/containeroo/echo/web"
)

// Run coordinates Echo and its optional profiling listener in the same process.
func Run(ctx context.Context, args []string, version string, stdout, stderr io.Writer) error {
	flags, err := parseFlags()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return err
	}
	if flags.Mode == "" {
		return app.Run(ctx, args, web.Assets, version, stdout, stderr)
	}

	ctx, stop := grace.SignalContext(ctx)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	group, groupCtx := errgroup.WithContext(ctx)

	enableSampling(flags.Mode)
	server := &http.Server{
		Addr:              flags.Address,
		Handler:           Handler(flags.Mode, flags.Token),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      protocol.MaxDuration + 15*time.Second,
		IdleTimeout:       5 * time.Second,
		MaxHeaderBytes:    8192,
	}
	group.Go(func() error {
		defer cancel()
		if err := grace.RunServer(groupCtx, server, nil); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return err
		}
		return nil
	})
	group.Go(func() error {
		defer cancel()
		return app.Run(groupCtx, args, web.Assets, version, stdout, stderr)
	})
	return group.Wait()
}
