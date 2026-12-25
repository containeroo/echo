package server

import (
	"net/http"

	"github.com/containeroo/echo/internal/http/auth"
	apiendpoint "github.com/containeroo/echo/internal/http/endpoint/api"
	"github.com/containeroo/echo/internal/http/middleware"
)

// apiAuthentication authenticates machine credentials or existing browser sessions.
func apiAuthentication(config Config) func(http.Handler) http.Handler {
	return middleware.AuthenticateAPI(
		config.Logger,
		config.PublicURL,
		auth.BearerAuthenticator{Tokens: config.Tokens},
		auth.BrowserPrincipal{Identity: config.Identity},
	)
}

// registerAPIRoutes registers versioned JSON resource routes with explicit permission boundaries.
func registerAPIRoutes(mux routeRegistrar, config Config) {
	api := apiendpoint.API{
		Groups:   config.Groups,
		Signals:  config.Signals,
		Secrets:  config.Secrets,
		Accounts: config.Identity.Accounts,
		Logger:   config.Logger,
	}
	access := newAPIAccess(config)

	mux.Handle("GET /api/v1/groups", access.authenticated(http.HandlerFunc(api.ListGroups)))
	mux.Handle("GET /api/v1/groups/{group}", access.read(http.HandlerFunc(api.GetGroup)))
	mux.Handle("GET /api/v1/groups/{group}/signals", access.read(http.HandlerFunc(api.ListSignals)))
	mux.Handle("GET /api/v1/groups/{group}/signals/{id}", access.read(http.HandlerFunc(api.GetSignal)))
	mux.Handle("POST /api/v1/groups/{group}/signals", access.write(http.HandlerFunc(api.SaveSignal)))
	mux.Handle("PUT /api/v1/groups/{group}/signals/{id}", access.write(http.HandlerFunc(api.SaveSignal)))
	mux.Handle("DELETE /api/v1/groups/{group}/signals/{id}", access.write(http.HandlerFunc(api.DeleteSignal)))
	mux.Handle("PUT /api/v1/groups/{group}/signals/{id}/receivers/{receiver}", access.write(http.HandlerFunc(api.SetSignalReceiverEnabled)))
	mux.Handle("GET /api/v1/groups/{group}/signals/{id}/history", access.read(http.HandlerFunc(api.SignalHistory)))
	mux.Handle("GET /api/v1/groups/{group}/history", access.read(http.HandlerFunc(api.History)))

	registerReceiverAPI(mux, "/api/v1/groups/{group}", access.read, access.write, api)
	registerSecretAPI(mux, "/api/v1/groups/{group}", access.read, access.write, api)

	mux.Handle("GET /api/v1/admin/groups", access.administrator(http.HandlerFunc(api.ListGroups)))
	mux.Handle("POST /api/v1/admin/groups", access.administrator(http.HandlerFunc(api.CreateGroup)))
	mux.Handle("PUT /api/v1/admin/groups/{group}", access.administrator(http.HandlerFunc(api.UpdateGroup)))
	mux.Handle("DELETE /api/v1/admin/groups/{group}", access.administrator(http.HandlerFunc(api.DeleteGroup)))
	mux.Handle("GET /api/v1/admin/users", access.administrator(http.HandlerFunc(api.ListUsers)))

	registerReceiverAPI(mux, "/api/v1/admin", access.administrator, access.administrator, api)
	registerSecretAPI(mux, "/api/v1/admin", access.administrator, access.administrator, api)
}

// registerReceiverAPI shares resource handlers between group and instance scopes.
func registerReceiverAPI(mux routeRegistrar, base string, read, write func(http.Handler) http.Handler, api apiendpoint.API) {
	mux.Handle("GET "+base+"/receivers", read(http.HandlerFunc(api.ListReceivers)))
	mux.Handle("GET "+base+"/receivers/{id}", read(http.HandlerFunc(api.GetReceiver)))
	mux.Handle("POST "+base+"/receivers", write(http.HandlerFunc(api.SaveReceiver)))
	mux.Handle("PUT "+base+"/receivers/{id}", write(http.HandlerFunc(api.SaveReceiver)))
	mux.Handle("DELETE "+base+"/receivers/{id}", write(http.HandlerFunc(api.DeleteReceiver)))
}

// registerSecretAPI shares write-only credential endpoints between authorized scopes.
func registerSecretAPI(mux routeRegistrar, base string, read, write func(http.Handler) http.Handler, api apiendpoint.API) {
	mux.Handle("GET "+base+"/secrets", read(http.HandlerFunc(api.ListSecrets)))
	mux.Handle("GET "+base+"/secrets/{name}", read(http.HandlerFunc(api.GetSecret)))
	mux.Handle("POST "+base+"/secrets", write(http.HandlerFunc(api.CreateSecret)))
	mux.Handle("PUT "+base+"/secrets/{name}", write(http.HandlerFunc(api.UpdateSecret)))
	mux.Handle("DELETE "+base+"/secrets/{name}", write(http.HandlerFunc(api.DeleteSecret)))
}
