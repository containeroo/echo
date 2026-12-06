package server

import (
	"net/http"

	appkithttpserver "github.com/containeroo/appkit/httpserver"

	"github.com/containeroo/echo/internal/http/endpoint"
)

// newManagement exposes health, readiness, and optional metrics without the application prefix.
func newManagement(config Config) http.Handler {
	routes := appkithttpserver.ManagementRoutes{
		Health:    endpoint.Health(),
		Readiness: endpoint.Ready(config.Ready),
	}

	if config.MetricsEnabled {
		routes.Metrics = config.Metrics.Metrics()
	}

	return appkithttpserver.NewManagement(routes)
}
