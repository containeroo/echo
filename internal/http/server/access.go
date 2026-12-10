package server

import (
	"net/http"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/middleware"
)

// browserAccess composes browser authentication with application access policies.
type browserAccess struct {
	// authenticate verifies the browser user.
	authenticate func(http.Handler) http.Handler
	// requireAdmin checks instance administrator privileges.
	requireAdmin func(http.Handler) http.Handler
	// groupScope authorizes the required group role and resolves the group scope.
	groupScope func(group.Role, http.Handler) http.Handler
	// globalScope authorizes instance administrators and attaches the global scope.
	globalScope func(http.Handler) http.Handler
}

// newBrowserAccess initializes the middleware shared by protected browser routes.
func newBrowserAccess(config Config) browserAccess {
	return browserAccess{
		authenticate: middleware.Authenticate(config.Identity, config.Logger, config.Pages.Problem),
		requireAdmin: middleware.RequireAdministrator(config.Groups, config.Pages.Problem),
		groupScope:   middleware.GroupScope(config.Groups, config.Pages.Problem),
		globalScope:  middleware.GlobalScope(config.Groups, config.Pages.Problem),
	}
}

// authenticated requires a verified browser user.
func (a browserAccess) authenticated(handler http.Handler) http.Handler {
	return a.authenticate(handler)
}

// administrator requires instance administrator privileges without setting a resource scope.
func (a browserAccess) administrator(handler http.Handler) http.Handler {
	return a.authenticate(a.requireAdmin(handler))
}

// scoped requires the specified group role and attaches the resolved group scope.
func (a browserAccess) scoped(role group.Role, handler http.Handler) http.Handler {
	return a.authenticate(a.groupScope(role, handler))
}

// global requires instance administrator privileges and attaches the global scope.
func (a browserAccess) global(handler http.Handler) http.Handler {
	return a.authenticate(a.globalScope(handler))
}

// allGroups attaches the aggregate scope of the authenticated user.
func (a browserAccess) allGroups(handler http.Handler) http.Handler {
	return a.authenticate(middleware.AllGroups(handler))
}

// apiAccess composes API authentication with resource access policies.
type apiAccess struct {
	// authenticate verifies the API principal and enforces request restrictions.
	authenticate func(http.Handler) http.Handler
	// requireRead authorizes group viewer access.
	requireRead func(http.Handler) http.Handler
	// requireWrite authorizes group member access.
	requireWrite func(http.Handler) http.Handler
	// requireAdmin authorizes instance access and attaches the global scope.
	requireAdmin func(http.Handler) http.Handler
}

// newAPIAccess initializes the middleware shared by versioned API routes.
func newAPIAccess(config Config) apiAccess {
	return apiAccess{
		authenticate: apiAuthentication(config),
		requireRead:  middleware.RequireGroupAPI(config.Groups, group.Viewer),
		requireWrite: middleware.RequireGroupAPI(config.Groups, group.Member),
		requireAdmin: middleware.RequireInstanceAPI(config.Groups),
	}
}

// authenticated requires a verified API principal without setting a resource scope.
func (a apiAccess) authenticated(handler http.Handler) http.Handler {
	return a.authenticate(handler)
}

// read requires group viewer access and attaches the group scope.
func (a apiAccess) read(handler http.Handler) http.Handler {
	return a.authenticate(a.requireRead(handler))
}

// write requires group member access and attaches the group scope.
func (a apiAccess) write(handler http.Handler) http.Handler {
	return a.authenticate(a.requireWrite(handler))
}

// administrator requires instance access and attaches the global scope.
func (a apiAccess) administrator(handler http.Handler) http.Handler {
	return a.authenticate(a.requireAdmin(handler))
}
