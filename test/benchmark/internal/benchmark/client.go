package benchmark

import (
	"context"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/load"
)

// loadListeners uses Docker DNS only for measured ping traffic; management scrapes remain on the host.
func loadListeners(config benchconfig.Config) []string {
	if config.Workload.ClientNetwork == "" {
		return config.ApplicationURLs()
	}
	urls := make([]string, len(config.Replicas))
	for i, replica := range config.Replicas {
		urls[i] = "http://" + replica.Container + ":8080"
	}
	return urls
}

// openLoadSession selects the host or the isolated native worker with the same load implementation.
func openLoadSession(ctx context.Context, config benchconfig.Config, urls [][]string) (load.Session, error) {
	w := config.Workload
	if w.ClientNetwork == "" {
		return load.NewSession(urls, w.Concurrency), nil
	}
	return load.OpenDockerSession(ctx, w.ClientNetwork, w.ClientImage, w.ClientContainer, urls, w.Concurrency)
}
