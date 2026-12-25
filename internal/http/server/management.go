package server

import (
	"net/http"

	appkithttpserver "github.com/containeroo/appkit/httpserver"
	managementendpoint "github.com/containeroo/echo/internal/http/endpoint/management"
)

// newManagement exposes health, readiness, and optional metrics without the application prefix.
func newManagement(config Config) http.Handler {
	routes := appkithttpserver.ManagementRoutes{
		Health:    managementendpoint.Health(),
		Readiness: managementendpoint.Ready(config.Ready),
	}

	if config.MetricsEnabled {
		routes.Metrics = config.Metrics.Metrics()
	}

	return appkithttpserver.NewManagement(routes)
}
