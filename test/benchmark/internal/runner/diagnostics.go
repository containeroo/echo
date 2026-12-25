package runner

import (
	"context"
	"io"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/diagnostics"
	"github.com/containeroo/echo/test/benchmark/internal/load"
	"github.com/containeroo/echo/test/benchmark/internal/outage"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// measurement contains the completed load and optional diagnostics from one admission window.
type measurement struct {
	// load contains the HTTP outcomes and latency distribution.
	load load.Result
	// resources contains sampled container utilization.
	resources map[string]benchreport.ResourceUsage
	// extended contains optional PostgreSQL diagnostics.
	extended *benchreport.ExtendedDiagnostics
	// profile records an optional completed runtime capture.
	profile *benchreport.Profile
	// outage records the optional scheduler outage observation.
	outage *benchreport.OutageResult
}

// measureWithDiagnostics coordinates the load, outage and optional diagnostic lifecycles.
func measureWithDiagnostics(
	ctx context.Context,
	session load.Session,
	config benchconfig.Config,
	settings outage.Settings,
	output io.Writer,
) (measurement, error) {
	diagnosticSession, err := diagnostics.Start(ctx, config.Database.Container, config.DiagnosticsInterval)
	if err != nil {
		return measurement{}, err
	}
	defer diagnosticSession.Close()

	outageCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	observationDone := outage.Start(outageCtx, settings, output)

	measured, resources, capture, err := measureWithProfile(ctx, session, config)
	if err != nil || ctx.Err() != nil {
		cancel()
	}

	extended, diagnosticErr := diagnosticSession.Finish(ctx)
	observation := <-observationDone

	if observation.Err != nil && err == nil {
		return measurement{}, observation.Err
	}

	if err != nil {
		return measurement{}, err
	}

	if config.DebugOutput() || measured.Failed() > 0 || measured.Successful == 0 {
		measured.Print(output)
	}

	if diagnosticErr != nil {
		return measurement{}, diagnosticErr
	}

	return measurement{
		load:      measured,
		resources: resources,
		extended:  extended,
		outage:    observation.Result,
		profile:   capture,
	}, nil
}
