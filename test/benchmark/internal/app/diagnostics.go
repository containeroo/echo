package app

import (
	"context"
	"io"
	"net/http"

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
	client *http.Client,
	urls [][]string,
	config benchconfig.Config,
	settings outage.Settings,
	output io.Writer,
) (measurement, error) {
	session, err := diagnostics.Start(ctx, config.Database.Container, config.DiagnosticsInterval)
	if err != nil {
		return measurement{}, err
	}
	defer session.Close()

	outageCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	observationDone := outage.Start(outageCtx, settings, output)
	measured, resources, capture, err := measureWithProfile(ctx, client, urls, config)
	if err != nil || ctx.Err() != nil {
		cancel()
	}
	extended, diagnosticErr := session.Finish(ctx)
	observation := <-observationDone
	if observation.Err != nil && err == nil {
		return measurement{}, observation.Err
	}
	measured.Print(output)
	if err != nil {
		return measurement{}, err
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
