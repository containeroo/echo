package server

import (
	frontendendpoint "github.com/containeroo/echo/internal/http/endpoint/frontend"
)

// registerPublicRoutes exposes optional one-time setup, local login, and OIDC callback.
func registerPublicRoutes(mux routeRegistrar, config Config) {
	// Do not register bootstrap endpoints for installations already initialized.
	// Once registered, their in-memory guards disable them after the first commit.
	if config.Identity.SetupRequired() {
		mux.Handle("GET /setup", frontendendpoint.SetupPage(config.Identity, config.Pages))
		mux.Handle("POST /setup", frontendendpoint.SetupLocal(config.Identity, config.Pages))
	}

	mux.Handle("GET /auth/local", frontendendpoint.LocalLoginPage(config.Identity, config.Pages))
	mux.Handle("GET /login", frontendendpoint.LoginPage(config.Identity, config.Pages))
	mux.Handle("POST /login", frontendendpoint.LoginLocal(config.Identity, config.Pages))
	mux.Handle("GET /auth/callback", frontendendpoint.OIDCCallback(config.Identity, config.Pages))
}
