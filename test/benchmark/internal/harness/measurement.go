package harness

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/containeroo/echo/test/benchmark/internal/config"
)

// measure runs the verified child command built under the checkout guard.
func (h harness) measure(ctx context.Context) error {
	h.printMeasurementSettings()

	command := exec.CommandContext(ctx, filepath.Join(h.workDir, "echo-benchmark"), h.measurementArgs()...)
	command.Env = append(os.Environ(), "ECHO_BENCHMARK_PROFILE_TOKEN="+h.stack.ProfileToken)
	command.Stdout, command.Stderr = os.Stdout, os.Stderr

	return command.Run()
}

// printMeasurementSettings identifies the deployment and optional runtime capture.
func (h harness) printMeasurementSettings() {
	fmt.Printf("Deployment: %s | Echo processes: %d | database pool: %d\n", h.settings.Layout, h.settings.Replicas, h.settings.Connections)
	fmt.Printf("Echo: %s | Management: %s\n", strings.Join(h.stack.Bases, ","), strings.Join(h.stack.Metrics, ","))
	fmt.Printf("Load generator location: %s\n", h.settings.Location)

	if h.settings.Profile != config.ProfileOff {
		fmt.Printf("Runtime profiling: %s, %s, first ingestion replica (diagnostic run)\n", h.settings.Profile, h.settings.ProfileDuration.String())
	}
}
