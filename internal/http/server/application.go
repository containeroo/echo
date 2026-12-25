package server

import (
	"net/http"

	frontendendpoint "github.com/containeroo/echo/internal/http/endpoint/frontend"
	"github.com/containeroo/echo/internal/http/middleware"
	httpkitmiddleware "github.com/containeroo/httpkit/middleware"
	"github.com/containeroo/httpkit/response"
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

	mux.Handle("GET /theme.css", http.HandlerFunc(config.Pages.ThemeStylesheet))
	mux.Handle("GET /static/icons/{name}", http.HandlerFunc(config.Pages.CatalogIcon))
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(config.Static))))
	registerBrowserRoutes(mux, config)

	if config.Tokens != nil {
		registerAPIRoutes(mux, config)
		mux.Handle("GET /api/openapi.yaml", apiAuthentication(config)(frontendendpoint.OpenAPI(config.Pages)))
	}

	return instrumentHTTP(mux, config, middleware.SecurityHeaders())
}

// instrumentHTTP wraps each public mux independently with the shared HTTP policy.
func instrumentHTTP(mux *http.ServeMux, config Config, headers httpkitmiddleware.Middleware) http.Handler {
	middlewares := []httpkitmiddleware.Middleware{headers}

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
	if config.MetricsEnabled {
		handler = config.Metrics.InstrumentHTTP(handler)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(response.NewRequestWriter(w, r), r)
	})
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
