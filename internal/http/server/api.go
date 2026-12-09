package server

import (
	"net/http"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/auth"
	"github.com/containeroo/echo/internal/http/endpoint"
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
	api := endpoint.API{
		Groups:   config.Groups,
		Signals:  config.Signals,
		Secrets:  config.Secrets,
		Accounts: config.Identity.Accounts,
		Logger:   config.Logger,
	}
	authn := apiAuthentication(config)
	read := middleware.RequireGroupAPI(config.Groups, group.Viewer)
	write := middleware.RequireGroupAPI(config.Groups, group.Member)
	admin := middleware.RequireInstanceAPI(config.Groups)

	mux.Handle("GET /api/v1/groups", authn(http.HandlerFunc(api.ListGroups)))
	mux.Handle("GET /api/v1/groups/{group}", authn(read(http.HandlerFunc(api.GetGroup))))
	mux.Handle("GET /api/v1/groups/{group}/signals", authn(read(http.HandlerFunc(api.ListSignals))))
	mux.Handle("GET /api/v1/groups/{group}/signals/{id}", authn(read(http.HandlerFunc(api.GetSignal))))
	mux.Handle("POST /api/v1/groups/{group}/signals", authn(write(http.HandlerFunc(api.SaveSignal))))
	mux.Handle("PUT /api/v1/groups/{group}/signals/{id}", authn(write(http.HandlerFunc(api.SaveSignal))))
	mux.Handle("DELETE /api/v1/groups/{group}/signals/{id}", authn(write(http.HandlerFunc(api.DeleteSignal))))
	mux.Handle("PUT /api/v1/groups/{group}/signals/{id}/receivers/{receiver}", authn(write(http.HandlerFunc(api.SetSignalReceiverEnabled))))
	mux.Handle("GET /api/v1/groups/{group}/signals/{id}/history", authn(read(http.HandlerFunc(api.SignalHistory))))
	mux.Handle("GET /api/v1/groups/{group}/history", authn(read(http.HandlerFunc(api.History))))

	registerReceiverAPI(mux, "/api/v1/groups/{group}", authn, read, write, api)
	registerSecretAPI(mux, "/api/v1/groups/{group}", authn, read, write, api)

	mux.Handle("GET /api/v1/admin/groups", authn(admin(http.HandlerFunc(api.ListGroups))))
	mux.Handle("POST /api/v1/admin/groups", authn(admin(http.HandlerFunc(api.CreateGroup))))
	mux.Handle("PUT /api/v1/admin/groups/{group}", authn(admin(http.HandlerFunc(api.UpdateGroup))))
	mux.Handle("DELETE /api/v1/admin/groups/{group}", authn(admin(http.HandlerFunc(api.DeleteGroup))))
	mux.Handle("GET /api/v1/admin/users", authn(admin(http.HandlerFunc(api.ListUsers))))

	registerReceiverAPI(mux, "/api/v1/admin", authn, admin, admin, api)
	registerSecretAPI(mux, "/api/v1/admin", authn, admin, admin, api)
}

// registerReceiverAPI shares resource handlers between group and instance scopes.
func registerReceiverAPI(mux routeRegistrar, base string, authn, read, write func(http.Handler) http.Handler, api endpoint.API) {
	mux.Handle("GET "+base+"/receivers", authn(read(http.HandlerFunc(api.ListReceivers))))
	mux.Handle("GET "+base+"/receivers/{id}", authn(read(http.HandlerFunc(api.GetReceiver))))
	mux.Handle("POST "+base+"/receivers", authn(write(http.HandlerFunc(api.SaveReceiver))))
	mux.Handle("PUT "+base+"/receivers/{id}", authn(write(http.HandlerFunc(api.SaveReceiver))))
	mux.Handle("DELETE "+base+"/receivers/{id}", authn(write(http.HandlerFunc(api.DeleteReceiver))))
}

// registerSecretAPI shares write-only credential endpoints between authorized scopes.
func registerSecretAPI(mux routeRegistrar, base string, authn, read, write func(http.Handler) http.Handler, api endpoint.API) {
	mux.Handle("GET "+base+"/secrets", authn(read(http.HandlerFunc(api.ListSecrets))))
	mux.Handle("GET "+base+"/secrets/{name}", authn(read(http.HandlerFunc(api.GetSecret))))
	mux.Handle("POST "+base+"/secrets", authn(write(http.HandlerFunc(api.CreateSecret))))
	mux.Handle("PUT "+base+"/secrets/{name}", authn(write(http.HandlerFunc(api.UpdateSecret))))
	mux.Handle("DELETE "+base+"/secrets/{name}", authn(write(http.HandlerFunc(api.DeleteSecret))))
}
