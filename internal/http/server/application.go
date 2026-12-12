package server

import (
	"net/http"

	httpkitmiddleware "github.com/containeroo/httpkit/middleware"
	"github.com/containeroo/httpkit/response"

	"github.com/containeroo/echo/internal/http/endpoint"
	"github.com/containeroo/echo/internal/http/middleware"
)

// routeRegistrar registers routes independently of their authentication policy.
type routeRegistrar interface {
	// Handle registers a method and path pattern with its handler.
	Handle(pattern string, handler http.Handler)
}

// browserRegistrar applies browser-only middleware to routes on the shared mux.
type browserRegistrar struct {
	// mux owns the application route table.
	mux *http.ServeMux
	// wrap applies setup refresh and browser write protection.
	wrap func(http.Handler) http.Handler
}

// Handle registers a browser handler with its shared security policy.
func (b browserRegistrar) Handle(pattern string, handler http.Handler) {
	b.mux.Handle(pattern, b.wrap(handler))
}

// newApplication composes routes and standard HTTP middleware.
func newApplication(config Config) http.Handler {
	mux := http.NewServeMux()

	if !config.DisableServer {
		mux.Handle("GET /theme.css", http.HandlerFunc(config.Pages.ThemeStylesheet))
		mux.Handle("GET /static/icons/{name}", http.HandlerFunc(config.Pages.CatalogIcon))
		mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(config.Static))))
		registerBrowserRoutes(mux, config)
		if config.Tokens != nil {
			registerAPIRoutes(mux, config)
			mux.Handle("GET /api/openapi.yaml", apiAuthentication(config)(endpoint.OpenAPI(config.Pages)))
		}
	}
	if !config.DisableIngestion {
		registerPingRoutes(mux, config)
	}

	middlewares := []httpkitmiddleware.Middleware{
		middleware.SecurityHeaders(),
	}

	if config.AccessLog {
		middlewares = append(middlewares, httpkitmiddleware.AccessLog(config.Logger,
			httpkitmiddleware.WithAccessLogFields(
				httpkitmiddleware.LogMethod,
				httpkitmiddleware.LogPath,
				httpkitmiddleware.LogStatus,
				httpkitmiddleware.LogDuration,
				httpkitmiddleware.LogErrorReference,
			),
		))
	}

	middlewares = append(middlewares,
		middleware.RecoverPanics(config.Logger),
	)

	handler := httpkitmiddleware.Chain(mux, middlewares...)
	var application http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(response.NewRequestWriter(w, r), r)
	})

	if config.MetricsEnabled {
		application = config.Metrics.InstrumentHTTP(application)
	}

	return application
}

// registerBrowserRoutes registers browser routes with their shared middleware.
func registerBrowserRoutes(mux *http.ServeMux, config Config) {
	browser := browserRegistrar{
		mux:  mux,
		wrap: browserMiddleware(config),
	}

	registerPublicRoutes(browser, config)
	registerProtectedRoutes(browser, config)
}

// browserMiddleware refreshes setup state and rejects cross-origin browser writes.
func browserMiddleware(config Config) func(http.Handler) http.Handler {
	protect := middleware.RejectCrossSiteWrites(config.PublicURL)

	return func(next http.Handler) http.Handler {
		next = protect(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := config.Identity.RefreshSetup(r.Context()); err != nil {
				http.Error(w, "Setup state unavailable", http.StatusServiceUnavailable)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// registerPingRoutes exposes machine reports independently of browser and API authentication.
func registerPingRoutes(mux *http.ServeMux, config Config) {
	limit := newPingLimiter(config.PingRateLimit, config.PingConcurrency)
	mux.Handle("/ping/{id}", limit.wrap(endpoint.Ping(config.Signals)))
	mux.Handle("/ping/{id}/fail", limit.wrap(endpoint.Fail(config.Signals)))
	mux.Handle("/ping/{id}/{action}", limit.wrap(endpoint.ExecutionPing(config.Signals)))
	mux.HandleFunc("/ping/", http.NotFound)
	mux.HandleFunc("/ping", http.NotFound)
}
