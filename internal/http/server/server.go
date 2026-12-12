// Package server provides Echo's passive application and management HTTP adapters.
package server

import (
	"net/http"

	appkithttpserver "github.com/containeroo/appkit/httpserver"
)

// New composes the route trees without owning application infrastructure.
func New(config Config) appkithttpserver.Handlers {
	var application http.Handler
	if !config.DisableServer || !config.DisableIngestion {
		application = newApplication(config)
	}

	return appkithttpserver.New(appkithttpserver.Config{
		Application: application,
		Management:  newManagement(config),
		RoutePrefix: config.RoutePrefix,
	})
}
