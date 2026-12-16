package harness

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/stack"
	"github.com/stretchr/testify/assert"
)

func TestMeasurementArguments(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	settings := config.Harness{
		Location:        "docker",
		Layout:          "split",
		Replicas:        3,
		Connections:     12,
		Duration:        30 * time.Second,
		Warmup:          5 * time.Second,
		Profile:         "cpu",
		ProfileDuration: 20 * time.Second,
		Results:         directory,
		Output:          "report.json",
	}
	environment := stack.New(settings, directory)
	environment.Bases = []string{"http://127.0.0.1:10082"}
	environment.Metrics = []string{"http://127.0.0.1:10081/metrics"}
	environment.Containers = []string{"ingestion"}
	environment.ObserverMetrics = []string{"http://127.0.0.1:20081/metrics"}
	environment.ObserverContainers = []string{"server"}
	environment.ProfileToken = "never-put-this-token-in-arguments"
	environment.ProfileURL = "http://127.0.0.1:10060"

	h := harness{
		settings: settings,
		stack:    environment,
		workDir:  directory,
		revision: "test-revision",
	}
	args := h.measurementArgs()

	assert.Contains(t, args, environment.ClientImage)
	assert.Contains(t, args, environment.ObserverMetrics[0])
	assert.Contains(t, args, environment.ProfileURL)
	assert.Contains(t, args, "test-revision")
	assert.Contains(t, args, filepath.Join(directory, "report.json"))
	assert.NotContains(t, args, environment.ProfileToken)
}
