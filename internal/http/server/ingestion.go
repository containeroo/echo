package server

import (
	"net/http"

	ingestionendpoint "github.com/containeroo/echo/internal/http/endpoint/ingestion"
	"github.com/containeroo/echo/internal/http/middleware"
	httpmiddleware "github.com/containeroo/httpkit/middleware"
)

// newIngestion serves machine reports without browser sessions or management routes.
func newIngestion(config Config) http.Handler {
	mux := http.NewServeMux()

	limit := newRequestLimiter(config.PingRateLimit, config.PingConcurrency)

	ping := limit.wrap(ingestionendpoint.Ping(config.Signals, config.Logger))
	execution := limit.wrap(ingestionendpoint.ExecutionPing(config.Signals, config.Logger))
	report := limit.wrap(ingestionendpoint.MetricReport(config.Signals, config.Logger))

	mux.Handle("/ping/{id}", httpmiddleware.Methods(ping, http.MethodGet, http.MethodPost))
	mux.Handle("/ping/{id}/{action}", httpmiddleware.Methods(execution, http.MethodGet, http.MethodPost))
	mux.Handle("/ping/{id}/report", httpmiddleware.Methods(report, http.MethodPost))
	mux.Handle("/ping/{id}/report/{action}", httpmiddleware.Methods(report, http.MethodPost))

	mux.HandleFunc("/ping/", http.NotFound)
	mux.HandleFunc("/ping", http.NotFound)

	return instrumentHTTP(mux, config, middleware.IngestionHeaders())
}
