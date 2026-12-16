package harness

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// measurementArgs forwards the exact fixture metadata to the existing measurement CLI.
func (h harness) measurementArgs() []string {
	args := []string{
		"run",
		"--url", strings.Join(h.stack.Bases, ","),
		"--metrics-url", strings.Join(h.stack.Metrics, ","),
		"--ids", filepath.Join(h.workDir, "ids"),
		"--concurrency", strconv.Itoa(h.settings.Concurrency),
		"--duration", h.settings.Duration.String(),
		"--warmup", h.settings.Warmup.String(),
		"--echo-container", strings.Join(h.stack.Containers, ","),
		"--postgres-container", h.stack.Postgres,
		"--postgres-image", h.settings.PostgresImage,
		"--database-connections", strconv.Itoa(h.settings.Connections),
		"--history-per-signal", strconv.Itoa(h.settings.History),
		"--ping-history-limit", strconv.Itoa(h.settings.PingLimit),
		"--expired-history-per-signal", strconv.Itoa(h.settings.ExpiredHistory),
		"--event-age-index", h.settings.EventIndex,
		"--ingestion-batch-size", strconv.Itoa(h.settings.BatchSize),
		"--ingestion-batch-delay", h.settings.BatchDelay.String(),
		"--ingestion-workers", strconv.Itoa(h.settings.Workers),
		"--ingestion-queue-size", strconv.Itoa(h.settings.QueueSize),
		"--outage-signals", strconv.Itoa(h.settings.Outage),
		"--expected-batch-size", strconv.Itoa(h.settings.ExpectedBatchSize),
		"--scheduler-batch-size", strconv.Itoa(h.settings.SchedulerBatchSize),
		"--revision", h.revision,
		"--topology", h.settings.Layout,
		"--process-count", strconv.Itoa(h.settings.Replicas),
		"--cpus-per-process", h.settings.CPUs,
		"--memory-per-process", h.settings.Memory,
		"--output", filepath.Join(h.settings.Results, h.settings.Output),
		"--summary=" + strconv.FormatBool(h.settings.Summary),
	}

	if h.settings.Location == "docker" {
		args = append(args,
			"--client-network", h.stack.Name,
			"--client-image", h.stack.ClientImage,
			"--client-container", h.stack.ClientContainer,
		)
	}

	if len(h.stack.ObserverMetrics) > 0 {
		args = append(args,
			"--observer-metrics-url", strings.Join(h.stack.ObserverMetrics, ","),
			"--observer-containers", strings.Join(h.stack.ObserverContainers, ","),
		)
	}

	if h.settings.Diagnostics {
		args = append(args, "--diagnostics-interval", h.settings.DiagnosticsInterval.String())
	}

	if h.settings.Analyze {
		args = append(args, "--analyze-after-warmup=true")
	}

	if h.settings.Explain {
		args = append(args, "--explain-sample-rate", strconv.FormatFloat(h.settings.ExplainRate, 'g', -1, 64))
	}

	if h.settings.Profile != "off" {
		args = append(args,
			"--profile-mode", h.settings.Profile,
			"--profile-url", h.stack.ProfileURL,
			"--profile-duration", h.settings.ProfileDuration.String(),
		)
	}

	return args
}

// measure runs the verified child command built under the checkout guard.
func (h harness) measure(ctx context.Context) error {
	fmt.Printf("Deployment: %s | Echo processes: %d | database pool: %d\n", h.settings.Layout, h.settings.Replicas, h.settings.Connections)
	fmt.Printf("Echo: %s | Management: %s\n", strings.Join(h.stack.Bases, ","), strings.Join(h.stack.Metrics, ","))
	fmt.Printf("Load generator location: %s\n", h.settings.Location)
	if h.settings.Profile != "off" {
		fmt.Printf("Runtime profiling: %s, %s, first ingestion replica (diagnostic run)\n", h.settings.Profile, h.settings.ProfileDuration.String())
	}

	command := exec.CommandContext(ctx, filepath.Join(h.workDir, "echo-benchmark"), h.measurementArgs()...)
	command.Env = append(os.Environ(), "ECHO_BENCHMARK_PROFILE_TOKEN="+h.stack.ProfileToken)
	command.Stdout, command.Stderr = os.Stdout, os.Stderr

	return command.Run()
}
