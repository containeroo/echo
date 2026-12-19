package server

import (
	"net/http"

	"github.com/containeroo/echo/internal/http/endpoint"
	"github.com/containeroo/echo/internal/http/middleware"
)

// newIngestion serves machine reports without browser sessions or management routes.
func newIngestion(config Config) http.Handler {
	mux := http.NewServeMux()

	limit := newRequestLimiter(config.PingRateLimit, config.PingConcurrency)

	mux.Handle("/ping/{id}", limit.wrap(endpoint.Ping(config.Signals)))
	mux.Handle("/ping/{id}/fail", limit.wrap(endpoint.Fail(config.Signals)))
	mux.Handle("/ping/{id}/{action}", limit.wrap(endpoint.ExecutionPing(config.Signals)))
	mux.HandleFunc("/ping/", http.NotFound)
	mux.HandleFunc("/ping", http.NotFound)

	return instrumentHTTP(mux, config, middleware.IngestionHeaders())
}
