package harness

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/stack"
)

// measurementArguments holds flags for the benchmark runner's run command.
type measurementArguments []string

// set preserves empty values that override runner defaults.
func (args *measurementArguments) set(flag, value string) {
	*args = append(*args, flag, value)
}

// integer encodes a decimal measurement parameter.
func (args *measurementArguments) integer(flag string, value int) {
	args.set(flag, strconv.Itoa(value))
}

// duration encodes a measurement interval.
func (args *measurementArguments) duration(flag string, value time.Duration) {
	args.set(flag, value.String())
}

// measurementArgs forwards the fixture metadata to the measurement CLI.
func (h harness) measurementArgs() []string {
	args := measurementArguments{"run"}
	args.configureEndpoints(h.stack)
	args.set("--ids", filepath.Join(h.workDir, "ids"))
	args.configureWorkload(h.settings)
	args.configureDeployment(h.settings, h.stack)
	args.configureHistory(h.settings)
	args.configureIngestion(h.settings)
	args.configureDiagnostics(h.settings, h.stack.ProfileURL)
	args.configureOutput(h.settings, h.revision)

	return args
}

// configureEndpoints associates each listener with its matching container.
func (args *measurementArguments) configureEndpoints(env *stack.Stack) {
	args.set("--url", strings.Join(env.Bases, ","))
	args.set("--metrics-url", strings.Join(env.Metrics, ","))
	args.set("--echo-container", strings.Join(env.Containers, ","))
	args.set("--postgres-container", env.Postgres)

	if len(env.ObserverMetrics) == 0 {
		return
	}

	args.set("--observer-metrics-url", strings.Join(env.ObserverMetrics, ","))
	args.set("--observer-containers", strings.Join(env.ObserverContainers, ","))
}

// configureWorkload passes the load phases and scheduler expectations.
func (args *measurementArguments) configureWorkload(s config.Harness) {
	args.integer("--concurrency", s.Concurrency)
	if s.Burst {
		*args = append(*args, "--burst=true")
	}

	args.duration("--duration", s.Duration)
	args.duration("--warmup", s.Warmup)

	args.integer("--outage-signals", s.Outage)
	args.integer("--expected-batch-size", s.ExpectedBatchSize)
	args.integer("--scheduler-batch-size", s.SchedulerBatchSize)
}

// configureDeployment records the resource budget and optional Docker client.
func (args *measurementArguments) configureDeployment(s config.Harness, env *stack.Stack) {
	args.set("--postgres-image", s.PostgresImage)
	args.integer("--database-connections", s.Connections)
	args.set("--topology", string(s.Layout))
	args.integer("--process-count", s.Replicas)
	args.set("--cpus-per-process", s.CPUs)
	args.set("--memory-per-process", s.Memory)

	if s.Location != config.ClientDocker {
		return
	}

	args.set("--client-network", env.Name)
	args.set("--client-image", env.ClientImage)
	args.set("--client-container", env.ClientContainer)
}

// configureHistory records fixture seeding, retention and indexing.
func (args *measurementArguments) configureHistory(s config.Harness) {
	args.integer("--history-per-signal", s.History)
	args.integer("--ping-history-limit", s.PingLimit)
	args.integer("--expired-history-per-signal", s.ExpiredHistory)

	if s.ScatterHistory {
		*args = append(*args, "--scatter-history=true")
	}

	args.set("--event-age-index", string(s.EventIndex))
}

// configureIngestion records the per-replica batch settings.
func (args *measurementArguments) configureIngestion(s config.Harness) {
	args.integer("--ingestion-batch-size", s.BatchSize)
	args.duration("--ingestion-batch-delay", s.BatchDelay)
	args.integer("--ingestion-workers", s.Workers)
	args.integer("--ingestion-queue-size", s.QueueSize)
}

// configureDiagnostics enables only the requested instrumentation.
func (args *measurementArguments) configureDiagnostics(s config.Harness, profileURL string) {
	if s.Diagnostics {
		args.duration("--diagnostics-interval", s.DiagnosticsInterval)
	}

	if s.Analyze {
		*args = append(*args, "--analyze-after-warmup=true")
	}

	if s.Explain {
		args.set("--explain-sample-rate", strconv.FormatFloat(s.ExplainRate, 'g', -1, 64))
	}

	if s.Profile == config.ProfileOff {
		return
	}

	args.set("--profile-mode", string(s.Profile))
	args.set("--profile-url", profileURL)
	args.duration("--profile-duration", s.ProfileDuration)
}

// configureOutput associates the verified report with the checked-out revision.
func (args *measurementArguments) configureOutput(s config.Harness, revision string) {
	args.set("--revision", revision)
	args.set("--output", filepath.Join(s.Results, s.Output))
	args.set("--report", string(config.EffectiveReport(s.Report, s.Summary)))

	if s.SQLWidth > 0 {
		args.set("--sql-width", strconv.Itoa(s.SQLWidth))
	}
}
