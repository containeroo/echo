package server

import (
	"net/http"

	"github.com/containeroo/echo/internal/http/endpoint"
	"github.com/containeroo/echo/internal/http/middleware"
)

// newStatus mounts a read-only route tree without browser sessions or path logging.
func newStatus(config Config) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /badges/{key}/{badge}", endpoint.StatusBadge(config.Status))
	mux.Handle("GET /signals/{key}", endpoint.StatusPage(config.Status))
	mux.Handle("GET /groups/{key}", endpoint.StatusGroup(config.Status))

	// Unlisted keys are bearer links. Never include them in the access log.
	config.AccessLog = false
	limit := newRequestLimiter(config.StatusRateLimit, 16)
	return limit.wrap(instrumentHTTP(mux, config, middleware.StatusHeaders()))
}
