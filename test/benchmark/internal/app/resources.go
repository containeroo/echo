package app

import (
	"context"
	"net/http"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/docker"
	"github.com/containeroo/echo/test/benchmark/internal/load"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// resourceResult transfers completed diagnostics from the resource sampler.
type resourceResult struct {
	// samples holds aggregated container usage.
	samples map[string]benchreport.ResourceUsage
	// err reports a failed diagnostic command.
	err error
}

// measureWithResources samples Docker separately from the HTTP load and stops it after the final drain.
func measureWithResources(
	ctx context.Context,
	client *http.Client,
	urls [][]string,
	config benchconfig.Config,
) (load.Result, map[string]benchreport.ResourceUsage, error) {
	sampleCtx, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan resourceResult, 1)
	go func() {
		samples, err := docker.Sample(sampleCtx, docker.Containers{
			Echo:     config.ContainerNames(),
			Postgres: config.Database.Container,
		})
		done <- resourceResult{
			samples: samples,
			err:     err,
		}
	}()
	measured := measureLoad(ctx, client, urls, config)
	stop()
	resources := <-done
	return measured, resources.samples, resources.err
}

// measureLoad enables completion timeline accounting only for diagnostic runs.
func measureLoad(ctx context.Context, client *http.Client, urls [][]string, config benchconfig.Config) load.Result {
	if config.DiagnosticsInterval > 0 || config.Database.ExplainSampleRate > 0 {
		return load.MeasureWithTimeline(ctx, client, urls, config.Workload.Concurrency, config.Workload.Duration, 2)
	}
	return load.Measure(ctx, client, urls, config.Workload.Concurrency, config.Workload.Duration, 2)
}
