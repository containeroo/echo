package main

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
		"--url", strings.Join(h.bases, ","),
		"--metrics-url", strings.Join(h.metrics, ","),
		"--ids", filepath.Join(h.workdir, "ids"),
		"--concurrency", strconv.Itoa(h.concurrency),
		"--duration", h.duration,
		"--warmup", h.warmup,
		"--echo-container", strings.Join(h.containers, ","),
		"--postgres-container", h.postgres,
		"--postgres-image", h.postgresImage,
		"--database-connections", strconv.Itoa(h.connections),
		"--history-per-signal", strconv.Itoa(h.history),
		"--ping-history-limit", strconv.Itoa(h.pingLimit),
		"--expired-history-per-signal", strconv.Itoa(h.expiredHistory),
		"--event-age-index", h.eventIndex,
		"--ingestion-batch-size", strconv.Itoa(h.batchSize),
		"--ingestion-batch-delay", h.batchDelay,
		"--ingestion-workers", strconv.Itoa(h.workers),
		"--ingestion-queue-size", strconv.Itoa(h.queueSize),
		"--outage-signals", strconv.Itoa(h.outage),
		"--expected-batch-size", strconv.Itoa(h.expectedBatchSize),
		"--scheduler-batch-size", strconv.Itoa(h.schedulerBatchSize),
		"--revision", h.revision,
		"--topology", h.layout,
		"--process-count", strconv.Itoa(h.replicas),
		"--cpus-per-process", h.cpus,
		"--memory-per-process", h.memory,
		"--output", filepath.Join(h.results, h.output),
		"--summary=" + strconv.FormatBool(h.summary),
	}

	if h.location == "docker" {
		args = append(args,
			"--client-network", h.name,
			"--client-image", h.clientImage,
			"--client-container", h.clientContainer,
		)
	}

	if len(h.observerMetrics) > 0 {
		args = append(args,
			"--observer-metrics-url", strings.Join(h.observerMetrics, ","),
			"--observer-containers", strings.Join(h.observerContainers, ","),
		)
	}

	if h.diagnostics {
		args = append(args, "--diagnostics-interval", h.diagnosticsInterval)
	}

	if h.analyze {
		args = append(args, "--analyze-after-warmup=true")
	}

	if h.explain {
		args = append(args, "--explain-sample-rate", h.explainRate)
	}

	if h.profile != "off" {
		args = append(args,
			"--profile-mode", h.profile,
			"--profile-url", h.profileURL,
			"--profile-duration", h.profileDuration,
		)
	}

	return args
}

// measure runs the verified child command built under the checkout guard.
func (h harness) measure(ctx context.Context) error {
	fmt.Printf("Deployment: %s | Echo processes: %d | database pool: %d\n", h.layout, h.replicas, h.connections)
	fmt.Printf("Echo: %s | Management: %s\n", strings.Join(h.bases, ","), strings.Join(h.metrics, ","))
	fmt.Printf("Load generator location: %s\n", h.location)
	if h.profile != "off" {
		fmt.Printf("Runtime profiling: %s, %s, first ingestion replica (diagnostic run)\n", h.profile, h.profileDuration)
	}

	command := exec.CommandContext(ctx, filepath.Join(h.workdir, "echo-benchmark"), h.measurementArgs()...)
	command.Env = append(os.Environ(), "ECHO_BENCHMARK_PROFILE_TOKEN="+h.profileToken)
	command.Stdout, command.Stderr = os.Stdout, os.Stderr

	return command.Run()
}
