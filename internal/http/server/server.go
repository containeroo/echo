// Package server assembles Echo's independent HTTP handlers.
package server

import (
	"net/http"

	"github.com/containeroo/echo/internal/role"
	"github.com/containeroo/httpkit/prefix"
)

// Handlers contains one isolated route tree per listener.
type Handlers struct {
	// Application serves the browser and management API.
	Application http.Handler
	// Ingestion accepts machine reports.
	Ingestion http.Handler
	// Status serves anonymous badges and published pages.
	Status http.Handler
	// Management exposes unprefixed operational endpoints.
	Management http.Handler
}

// New mounts only the public routes enabled by the selected roles.
func New(config Config) Handlers {
	mount := func(name role.Name, build func(Config) http.Handler) http.Handler {
		if !config.Roles.Enabled(name) {
			return nil
		}

		return prefix.MountUnderPrefixWithOptions(build(config), config.RoutePrefix, prefix.WithRedirectRewriting())
	}

	return Handlers{
		Application: mount(role.Server, newApplication),
		Ingestion:   mount(role.Ingestion, newIngestion),
		Status:      mount(role.Status, newStatus),
		Management:  newManagement(config),
	}
}
