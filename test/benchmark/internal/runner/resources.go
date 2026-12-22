package runner

import (
	"context"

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
	session load.Session,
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

	measured, err := measureLoad(ctx, session, config)
	stop()
	resources := <-done

	if err != nil {
		return measured, resources.samples, err
	}

	return measured, resources.samples, resources.err
}

// measureLoad enables completion timeline accounting only for diagnostic runs.
func measureLoad(ctx context.Context, session load.Session, config benchconfig.Config) (load.Result, error) {
	if config.Workload.Burst {
		return measureBurst(ctx, session, config)
	}
	timeline := config.DiagnosticsInterval > 0 || config.Database.ExplainSampleRate > 0
	return session.Measure(ctx, config.Workload.Duration, 2, timeline)
}
