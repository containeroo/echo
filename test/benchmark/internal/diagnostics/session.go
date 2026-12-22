package diagnostics

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/report"
)

// Session owns the extended diagnostic boundaries and activity sampler for one measurement.
type Session struct {
	// container identifies the isolated PostgreSQL container.
	container string
	// interval records the requested activity sampling interval.
	interval time.Duration
	// statements contains the initial cumulative SQL counters.
	statements statementSnapshot
	// cpu contains the initial integrated CPU counters.
	cpu cpuSnapshot
	// stop cancels the background activity sampler.
	stop context.CancelFunc
	// done transfers completed activity observations.
	done chan activityResult
}

// Start captures initial counters and starts sampling, or returns nil when disabled.
func Start(ctx context.Context, container string, interval time.Duration) (*Session, error) {
	if interval == 0 {
		return nil, nil
	}

	statements, err := readStatements(ctx, container)
	if err != nil {
		return nil, err
	}

	cpu, err := readCPU(ctx, container)
	if err != nil {
		return nil, err
	}

	sampleCtx, stop := context.WithCancel(ctx)
	session := &Session{
		container:  container,
		interval:   interval,
		statements: statements,
		cpu:        cpu,
		stop:       stop,
		done:       make(chan activityResult, 1),
	}
	go func() { session.done <- sampleActivity(sampleCtx, container, interval) }()
	return session, nil
}

// Close stops sampling on both successful and failed measurements.
func (s *Session) Close() {
	if s != nil {
		s.stop()
	}
}

// Finish stops sampling and collects final counters; call it once after draining the load.
func (s *Session) Finish(ctx context.Context) (*report.ExtendedDiagnostics, error) {
	if s == nil {
		return nil, nil
	}
	s.Close()
	activity := <-s.done

	if activity.err != nil {
		return nil, fmt.Errorf("sample backend activity: %w", activity.err)
	}

	cpu, err := readCPU(ctx, s.container)
	if err != nil {
		return nil, err
	}

	usage, err := cpuDifference(s.cpu, cpu)
	if err != nil {
		return nil, err
	}

	statements, err := readStatements(ctx, s.container)
	if err != nil {
		return nil, err
	}

	costs, err := statementDifference(s.statements, statements)
	if err != nil {
		return nil, err
	}

	return &report.ExtendedDiagnostics{
		Interval:        s.interval,
		ActivitySamples: activity.samples,
		Activity:        activity.activity,
		History:         activity.history,
		Statements:      slices.Clone(costs[:min(len(costs), statementLimit)]),
		StatementWAL:    report.RankStatementWAL(costs),
		CPU:             usage,
	}, nil
}
