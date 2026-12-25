package api

import (
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
)

// apiResourceRequest builds a request with an authenticated browser principal and group scope.
func apiResourceRequest(method, body, pathKey, pathValue string) *http.Request {
	r := httptest.NewRequest(method, "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if pathKey != "" {
		r.SetPathValue(pathKey, pathValue)
	}
	ctx := apitoken.WithPrincipal(r.Context(), apitoken.Principal{Username: "alice"})
	ctx = group.WithScope(ctx, group.Scope{Actor: "alice", GroupID: "group-id"})
	return r.WithContext(ctx)
}
