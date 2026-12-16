// Package stack owns disposable benchmark containers and their connection endpoints.
package stack

import (
	"path/filepath"

	"github.com/containeroo/echo/test/benchmark/internal/config"
)

// Stack owns one isolated benchmark's generated names, endpoints and configuration.
type Stack struct {
	// settings is validated before any resources are allocated.
	settings config.Harness
	// workDir contains transient binaries and the seeded UUID list.
	workDir string
	// Name identifies the isolated Docker network and resource prefix.
	Name string
	// Postgres identifies the database container.
	Postgres string
	// image identifies the locally built Echo image.
	image string
	// ClientImage identifies the locally built load worker image.
	ClientImage string
	// ClientContainer names the Docker-native load worker.
	ClientContainer string
	// apps tracks every attempted application container for cleanup.
	apps []string
	// Bases contains ingestion URLs in replica order.
	Bases []string
	// Metrics contains the corresponding management metrics URLs.
	Metrics []string
	// Containers contains the corresponding container names.
	Containers []string
	// ObserverMetrics contains management URLs for non-ingestion processes.
	ObserverMetrics []string
	// ObserverContainers contains the corresponding observer container names.
	ObserverContainers []string
	// allMetrics includes every replica for scheduler readiness.
	allMetrics []string
	// ProfileToken authenticates requests to the private profiling endpoint.
	ProfileToken string
	// ProfileURL is the private profiling listener URL.
	ProfileURL string
}

// New identifies the resources owned by one disposable benchmark.
func New(s config.Harness, directory string) *Stack {
	name := filepath.Base(directory)

	return &Stack{
		settings:        s,
		workDir:         directory,
		Name:            name,
		Postgres:        name + "-postgres",
		image:           "echo-benchmark:" + name,
		ClientImage:     "echo-benchmark-client:" + name,
		ClientContainer: name + "-client",
	}
}
