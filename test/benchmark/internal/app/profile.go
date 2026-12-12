package app

import (
	"context"
	"net/http"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/load"
	"github.com/containeroo/echo/test/benchmark/internal/profile"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// measureWithProfile overlaps optional runtime sampling with measured HTTP traffic only.
func measureWithProfile(ctx context.Context, client *http.Client, urls [][]string, config benchconfig.Config) (load.Result, map[string]benchreport.ResourceUsage, *benchreport.Profile, error) {
	if config.Profiling.Mode == "" {
		measured, resources, err := measureWithResources(ctx, client, urls, config)
		return measured, resources, nil, err
	}
	captureCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	capture := profile.Start(captureCtx, config.Profiling, config.OutputFile)
	measured, resources, err := measureWithResources(ctx, client, urls, config)
	// Never let unfinished profiling extend the admission window or overlap final verification.
	cancel()
	result := <-capture
	if err != nil {
		return measured, resources, nil, err
	}
	return measured, resources, result.Profile, result.Err
}
