package server

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/auth"
	frontendendpoint "github.com/containeroo/echo/internal/http/endpoint/frontend"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/role"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/internal/status"
	"github.com/containeroo/echo/internal/system"
)

// Metrics supplies optional exposition and application request instrumentation.
type Metrics interface {
	// Metrics returns the management exposition handler.
	Metrics() http.Handler
	// InstrumentHTTP wraps the completed HTTP application.
	InstrumentHTTP(http.Handler) http.Handler
}

// Config composes application, authentication and HTTP infrastructure dependencies.
type Config struct {
	// Roles selects the route trees mounted alongside management.
	Roles role.Set
	// Status supplies the anonymous read model.
	Status status.Reader
	// StatusRateLimit bounds anonymous reads per second.
	StatusRateLimit int
	// RoutePrefix applies to all listeners except management.
	RoutePrefix string
	// PublicURL is the browser-visible address used for same-origin validation.
	PublicURL string
	// Static contains the embedded CSS files.
	Static fs.FS
	// Pages renders escaped HTML responses.
	Pages *frontendendpoint.Pages
	// Logger records server errors and optional HTTP access logs.
	Logger *slog.Logger
	// AccessLog enables shared HTTPkit request logging.
	AccessLog bool
	// Ready probes the Web UI credential/session storage by querying PostgreSQL.
	Ready func(context.Context) error
	// MetricsEnabled exposes Prometheus metrics and enables request instrumentation.
	MetricsEnabled bool
	// Metrics supplies Prometheus exposition and HTTP request instrumentation when enabled.
	Metrics Metrics
	// PingRateLimit bounds ping requests per second for this instance; zero disables it.
	PingRateLimit int
	// PingConcurrency bounds concurrent ping requests for this instance; zero disables it.
	PingConcurrency int

	// Authentication boundary.
	// Identity handles Appkit local, OIDC, or trusted-proxy authentication.
	Identity *auth.Service

	// Application operations.
	// Tokens provides opaque API credential management and authentication.
	Tokens apitoken.Repository
	// Secrets provides authorized named credential management.
	Secrets secret.Repository
	// Groups provides group administration and current permission checks.
	Groups group.Repository
	// Signals provides administrative and ingestion operations.
	Signals signal.Operations
	// ReceiverIcons reads authorized receiver-owned image bytes.
	ReceiverIcons frontendendpoint.ReceiverIconReader
	// TestReceiver sends one test notification using a saved receiver.
	TestReceiver func(context.Context, string, signal.EventKind) error
	// Maintenance provides access to database housekeeping operations.
	Maintenance maintenance.RequestStore
	// System provides optional on-demand operational inspection.
	System *system.Service
}
