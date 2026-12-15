// Package server assembles Echo's independent HTTP handlers.
package server

import (
	"net/http"

	"github.com/containeroo/httpkit/prefix"
)

// Handlers contains one isolated route tree per listener.
type Handlers struct {
	// Application serves the browser and management API.
	Application http.Handler
	// Ingestion accepts machine reports.
	Ingestion http.Handler
	// Management exposes unprefixed operational endpoints.
	Management http.Handler
}

// New mounts only the public routes enabled by the selected roles.
func New(config Config) Handlers {
	handlers := Handlers{Management: newManagement(config)}

	if !config.DisableServer {
		handlers.Application = prefix.MountUnderPrefixWithOptions(newApplication(config), config.RoutePrefix, prefix.WithRedirectRewriting())
	}

	if !config.DisableIngestion {
		handlers.Ingestion = prefix.MountUnderPrefixWithOptions(newIngestion(config), config.RoutePrefix, prefix.WithRedirectRewriting())
	}

	return handlers
}
