package server

import (
	"net/http"

	statusendpoint "github.com/containeroo/echo/internal/http/endpoint/status"
	"github.com/containeroo/echo/internal/http/middleware"
)

// newStatus mounts a read-only route tree without browser sessions or path logging.
func newStatus(config Config) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /badges/{key}/{badge}", statusendpoint.StatusBadge(config.Status))
	mux.Handle("GET /signals/{key}", statusendpoint.StatusPage(config.Status))
	mux.Handle("GET /groups/{key}", statusendpoint.StatusGroup(config.Status))

	// Unlisted keys are bearer links. Never include them in the access log.
	config.AccessLog = false
	limit := newRequestLimiter(config.StatusRateLimit, 16)
	return limit.wrap(instrumentHTTP(mux, config, middleware.StatusHeaders()))
}
