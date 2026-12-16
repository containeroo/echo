// Package server is a disposable trusted-proxy test fixture, never a production gateway.
package server

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

// testUsers defines synthetic identities for the trusted-proxy integration tests.
var testUsers = map[string]string{
	"proxy-member":   "echo-users",
	"proxy-denied":   "echo-users-extra",
	"proxy-no-group": "",
	"proxy-pending":  "echo-users",
	"admin":          "echo-users",
}

// testPassword is deliberately public and valid only in the isolated fixture.
const testPassword = "e2e-password-123"

// Run starts the local synthetic identity gateway in Echo's network namespace.
func Run(stderr io.Writer) error {
	target := &url.URL{
		Scheme: "http",
		Host:   "127.0.0.1:8080",
	}

	server := &http.Server{
		Addr:              "0.0.0.0:8090",
		Handler:           handler(target),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
	}

	if err := server.ListenAndServe(); err != nil {
		fmt.Fprintln(stderr, "server:", err) // nolint:errcheck
		return err
	}

	return nil
}

// handler strips all caller identity assertions and forwards only verified test users.
func handler(target *url.URL) http.Handler {
	proxy := &httputil.ReverseProxy{Rewrite: func(request *httputil.ProxyRequest) {
		request.SetURL(target)
		// Echo's cross-site protection needs the original public host, not the upstream host.
		request.Out.Host = request.In.Host
	}}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, name := range []string{"X-E2E-Verified-User", "X-E2E-Verified-Groups", "X-Forwarded-For", "Forwarded"} {
			r.Header.Del(name)
		}

		if !authenticate(w, r) {
			return
		}

		proxy.ServeHTTP(w, r)
	})
}

// authenticate replaces Basic credentials with a verified synthetic identity.
func authenticate(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
		return true
	}

	user, password, valid := r.BasicAuth()
	groups, known := testUsers[user]

	if !valid || !known || password != testPassword {
		w.Header().Set("WWW-Authenticate", `Basic realm="Echo E2E"`)
		w.WriteHeader(http.StatusUnauthorized)
		return false
	}

	r.Header.Del("Authorization")
	r.Header.Set("X-E2E-Verified-User", user)

	if groups != "" {
		r.Header.Set("X-E2E-Verified-Groups", groups)
	}

	return true
}
