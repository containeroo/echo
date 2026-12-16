package run

import (
	"errors"
	"slices"
	"strings"

	"github.com/containeroo/tinyflags"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
)

// registerConnectionFlags binds matching application, management and diagnostic endpoints.
func registerConnectionFlags(tf *tinyflags.FlagSet, endpoints *connectionFlags) {
	tf.StringVar(&endpoints.urls, "url", "", "Comma-separated Echo application URLs").
		Section(sectionConnection).
		Required()
	tf.StringVar(&endpoints.metricsURLs, "metrics-url", "", "Matching comma-separated Echo metrics URLs").
		Section(sectionConnection).
		Required()
	tf.StringVar(&endpoints.containers, "echo-container", "", "Matching comma-separated Echo container names").
		Section(sectionConnection)
	tf.StringVar(&endpoints.observerMetrics, "observer-metrics-url", "", "Comma-separated metrics URLs for non-ingestion processes").
		Section(sectionConnection)
	tf.StringVar(&endpoints.observerContainers, "observer-containers", "", "Matching Docker containers for non-ingestion processes").
		Section(sectionConnection)
}

// connectionFlags holds the external comma-separated input until parsing finishes.
type connectionFlags struct {
	// urls lists application listeners.
	urls string
	// metricsURLs lists corresponding management endpoints.
	metricsURLs string
	// containers lists optional corresponding Docker container names.
	containers string
	// observerMetrics lists non-ingestion management endpoints.
	observerMetrics string
	// observerContainers lists their corresponding Docker containers.
	observerContainers string
}

// apply resolves positional listener lists and validates the completed configuration.
func (f connectionFlags) apply(config *benchconfig.Config) error {
	replicas, err := f.replicas()
	if err != nil {
		return err
	}

	observers, err := f.observers()
	if err != nil {
		return err
	}

	config.Replicas = replicas
	config.Observers = observers
	return config.Validate()
}

// observers converts optional non-ingestion diagnostic endpoints into matched records.
func (f connectionFlags) observers() ([]benchconfig.Observer, error) {
	if f.observerMetrics == "" {
		if f.observerContainers != "" {
			return nil, errors.New("observer containers require matching metrics endpoints")
		}
		return nil, nil
	}
	metrics := strings.Split(f.observerMetrics, ",")
	containers := make([]string, len(metrics))
	if f.observerContainers != "" {
		containers = strings.Split(f.observerContainers, ",")
		if len(containers) != len(metrics) {
			return nil, errors.New("observer containers require matching metrics endpoints")
		}
	}
	observers := make([]benchconfig.Observer, len(metrics))
	for i := range metrics {
		observers[i] = benchconfig.Observer{MetricsURL: metrics[i], Container: containers[i]}
	}
	return observers, nil
}

// replicas converts positional CLI lists into matched replica configurations once.
func (f connectionFlags) replicas() ([]benchconfig.Replica, error) {
	urls := strings.Split(f.urls, ",")
	metrics := strings.Split(f.metricsURLs, ",")
	containers := make([]string, len(urls))
	if f.containers != "" {
		containers = strings.Split(f.containers, ",")
		if slices.Contains(containers, "") {
			return nil, errors.New("replica endpoints must be distinct and nonempty")
		}
	}
	if len(urls) != len(metrics) || len(urls) != len(containers) {
		return nil, errors.New("each replica requires matching application, metrics and optional Docker endpoints")
	}
	replicas := make([]benchconfig.Replica, len(urls))
	for i, url := range urls {
		replicas[i] = benchconfig.Replica{
			URL:        url,
			MetricsURL: metrics[i],
			Container:  containers[i],
		}
	}
	return replicas, nil
}
