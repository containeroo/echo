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

	ping := limit.wrap(endpoint.Ping(config.Signals, config.Logger))
	execution := limit.wrap(endpoint.ExecutionPing(config.Signals, config.Logger))
	report := limit.wrap(endpoint.MetricReport(config.Signals, config.Logger))

	mux.Handle("GET /ping/{id}", ping)
	mux.Handle("POST /ping/{id}", ping)

	mux.Handle("GET /ping/{id}/{action}", execution)
	mux.Handle("POST /ping/{id}/{action}", execution)

	mux.Handle("POST /ping/{id}/report", report)
	mux.Handle("POST /ping/{id}/report/{action}", report)

	mux.HandleFunc("/ping/", http.NotFound)
	mux.HandleFunc("/ping", http.NotFound)

	return instrumentHTTP(mux, config, middleware.IngestionHeaders())
}
