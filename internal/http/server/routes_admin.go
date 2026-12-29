package server

import (
	"net/http"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	frontendendpoint "github.com/containeroo/echo/internal/http/endpoint/frontend"
	"github.com/containeroo/echo/internal/http/middleware"
)

// registerProtectedRoutes registers authenticated account, group and instance routes.
func registerProtectedRoutes(mux routeRegistrar, config Config) {
	access := newBrowserAccess(config)

	mux.Handle("GET /group-icons/{id}", access.allGroups(frontendendpoint.GroupIcon(config.Groups, config.Pages)))
	mux.Handle("GET /receiver-icons/{id}", access.allGroups(frontendendpoint.ReceiverIcon(config.ReceiverIcons, config.Pages)))

	if config.Tokens != nil {
		registerTokenRoutes(mux, config, access)
	}
	registerInstanceRoutes(mux, config, access)
	registerAccountRoutes(mux, config, access)
	registerGroupRoutes(mux, config, access)
}

// registerTokenRoutes registers browser-only token management and API documentation.
func registerTokenRoutes(mux routeRegistrar, config Config, access browserAccess) {
	mux.Handle("GET /api/docs", access.authenticated(frontendendpoint.APIDocs(config.Pages)))

	personal := access.authenticated(frontendendpoint.APITokens(config.Tokens, config.Pages, apitoken.Personal))
	groupTokens := access.scoped(group.Manager, frontendendpoint.APITokens(config.Tokens, config.Pages, apitoken.Group))
	instance := access.administrator(frontendendpoint.APITokens(config.Tokens, config.Pages, apitoken.AllKinds))

	mux.Handle("GET /account/api-tokens", personal)
	mux.Handle("POST /account/api-tokens", personal)
	mux.Handle("GET /groups/{group}/settings/api-tokens", groupTokens)
	mux.Handle("POST /groups/{group}/settings/api-tokens", groupTokens)
	mux.Handle("GET /admin/api-tokens", instance)
	mux.Handle("POST /admin/api-tokens", instance)
}

// registerInstanceRoutes registers administrator-only instance management.
func registerInstanceRoutes(mux routeRegistrar, config Config, access browserAccess) {
	users := access.administrator(frontendendpoint.Users(config.Identity, config.Pages))
	mux.Handle("GET /admin/users", users)
	mux.Handle("POST /admin/users", users)

	groups := access.administrator(frontendendpoint.Groups(config.Groups, config.Pages))
	mux.Handle("GET /admin/groups", groups)
	mux.Handle("POST /admin/groups", groups)

	secrets := access.global(frontendendpoint.Secrets(config.Secrets, config.Pages))
	mux.Handle("GET /api/secrets/environment-policy", access.administrator(http.HandlerFunc(frontendendpoint.EnvironmentPolicy)))
	mux.Handle("GET /admin/secrets", secrets)
	mux.Handle("POST /admin/secrets", secrets)

	receivers := access.global(frontendendpoint.Receivers(config.Signals, config.Pages))
	mux.Handle("GET /admin/receivers", receivers)
	mux.Handle("GET /admin/receivers/new", receivers)
	mux.Handle("GET /admin/receivers/{id}", access.global(frontendendpoint.ReceiverDetail(config.Signals, config.Pages)))
	mux.Handle("GET /admin/receivers/{id}/edit", receivers)
	mux.Handle("POST /admin/receivers", access.global(frontendendpoint.SaveReceiver(config.Signals, config.Pages)))
	mux.Handle("POST /admin/receivers/preview", access.global(http.HandlerFunc(frontendendpoint.ReceiverPreview)))
	mux.Handle("POST /admin/receivers/{id}/test", access.global(frontendendpoint.TestReceiver(config.TestReceiver, config.Pages)))
	mux.Handle("POST /admin/receivers/delete", access.global(frontendendpoint.DeleteReceiver(config.Signals, config.Pages)))
	if config.System != nil {
		mux.Handle("GET /admin/system", access.administrator(frontendendpoint.System(config.System, config.Pages)))
		mux.Handle("POST /admin/system", access.administrator(frontendendpoint.RefreshSystem(config.System, config.Pages)))
	}
	mux.Handle("GET /maintenance", access.administrator(frontendendpoint.Maintenance(config.Maintenance, config.Pages)))
	mux.Handle("POST /maintenance", access.administrator(frontendendpoint.RunMaintenance(config.Maintenance, config.Pages)))
}

// registerAccountRoutes registers account preferences and session management.
func registerAccountRoutes(mux routeRegistrar, config Config, access browserAccess) {
	mux.Handle("POST /preferences/profile", access.authenticated(frontendendpoint.SaveProfile(config.Identity, config.Pages)))
	mux.Handle("POST /preferences/theme", access.authenticated(http.HandlerFunc(config.Pages.SaveTheme)))
	mux.Handle("GET /preferences", access.authenticated(frontendendpoint.Preferences(config.Pages)))
	mux.Handle("GET /account/password", access.authenticated(frontendendpoint.PasswordPage(config.Identity, config.Pages)))
	mux.Handle("POST /account/password", access.authenticated(frontendendpoint.ChangePassword(config.Identity, config.Pages)))
	mux.Handle("POST /logout", access.authenticated(frontendendpoint.Logout(config.Identity, config.Pages)))
}

// registerGroupRoutes registers aggregate views and group-scoped resource operations.
func registerGroupRoutes(mux routeRegistrar, config Config, access browserAccess) {
	dashboard := access.allGroups(frontendendpoint.Dashboard(config.Signals, config.Pages))
	if config.Identity.SetupRequired() {
		dashboard = middleware.RedirectToSetup(config.Identity)(dashboard)
	}
	mux.Handle("GET /{$}", dashboard)
	mux.Handle("GET /history", access.allGroups(frontendendpoint.History(config.Signals, config.Pages)))

	mux.Handle("GET /groups/{group}", access.scoped(group.Viewer, frontendendpoint.GroupHome(config.Pages)))
	mux.Handle("GET /groups/{group}/signals", access.scoped(group.Viewer, frontendendpoint.Dashboard(config.Signals, config.Pages)))
	mux.Handle("GET /groups/{group}/history", access.scoped(group.Viewer, frontendendpoint.History(config.Signals, config.Pages)))
	mux.Handle("GET /groups/{group}/signals/{id}", access.scoped(group.Viewer, frontendendpoint.SignalDetail(config.Signals, config.Pages)))
	mux.Handle("POST /groups/{group}/signals/{id}/sharing", access.scoped(group.Manager, frontendendpoint.SaveSharing(config.Signals, config.Pages)))
	mux.Handle("POST /groups/{group}/history/notifications/{id}/retry", access.scoped(group.Manager, frontendendpoint.RetryNotification(config.Signals, config.Pages)))

	secrets := access.scoped(group.Member, frontendendpoint.Secrets(config.Secrets, config.Pages))
	mux.Handle("GET /groups/{group}/secrets", secrets)
	mux.Handle("POST /groups/{group}/secrets", secrets)
	mux.Handle("GET /groups/{group}/receivers", access.scoped(group.Viewer, frontendendpoint.Receivers(config.Signals, config.Pages)))

	receiverEditor := access.scoped(group.Member, frontendendpoint.Receivers(config.Signals, config.Pages))
	mux.Handle("GET /groups/{group}/receivers/new", receiverEditor)
	mux.Handle("GET /groups/{group}/receivers/{id}", access.scoped(group.Viewer, frontendendpoint.ReceiverDetail(config.Signals, config.Pages)))
	mux.Handle("GET /groups/{group}/receivers/{id}/edit", receiverEditor)

	mux.Handle("GET /groups/{group}/signals/{id}/view", access.scoped(group.Viewer, frontendendpoint.SignalForm(config.Signals, config.Pages)))
	signalEditor := access.scoped(group.Member, frontendendpoint.SignalForm(config.Signals, config.Pages))
	mux.Handle("GET /groups/{group}/signals/new", signalEditor)
	mux.Handle("GET /groups/{group}/signals/{id}/edit", signalEditor)
	mux.Handle("GET /groups/{group}/signals/preview", access.scoped(group.Member, http.HandlerFunc(frontendendpoint.CronPreview)))
	mux.Handle("POST /groups/{group}/signals", access.scoped(group.Member, frontendendpoint.SaveSignal(config.Signals, config.Pages)))
	mux.Handle("POST /groups/{group}/signals/{id}/assign", access.scoped(group.Member, frontendendpoint.AssignSignalReceiver(config.Signals, config.Pages)))
	mux.Handle("POST /groups/{group}/signals/{id}/pause", access.scoped(group.Member, frontendendpoint.PauseSignal(config.Signals, config.Pages)))
	mux.Handle("POST /groups/{group}/signals/{id}/resume", access.scoped(group.Member, frontendendpoint.ResumeSignal(config.Signals, config.Pages)))
	mux.Handle("POST /groups/{group}/signals/{id}/reset-runtime-baseline", access.scoped(group.Member, frontendendpoint.ResetRuntimeBaseline(config.Signals, config.Pages)))
	mux.Handle("POST /groups/{group}/signals/delete", access.scoped(group.Member, frontendendpoint.DeleteSignal(config.Signals, config.Pages)))
	mux.Handle("GET /groups/{group}/signals/move/receivers", access.scoped(group.Manager, frontendendpoint.MoveSignalReceivers(config.Groups, config.Signals, config.Pages)))
	mux.Handle("POST /groups/{group}/signals/move", access.scoped(group.Manager, frontendendpoint.MoveSignal(config.Groups, config.Signals, config.Pages)))
	mux.Handle("POST /groups/{group}/receivers", access.scoped(group.Member, frontendendpoint.SaveReceiver(config.Signals, config.Pages)))
	mux.Handle("POST /groups/{group}/receivers/preview", access.scoped(group.Member, http.HandlerFunc(frontendendpoint.ReceiverPreview)))
	mux.Handle("POST /groups/{group}/receivers/{id}/test", access.scoped(group.Member, frontendendpoint.TestReceiver(config.TestReceiver, config.Pages)))
	mux.Handle("POST /groups/{group}/receivers/delete", access.scoped(group.Member, frontendendpoint.DeleteReceiver(config.Signals, config.Pages)))

	settings := access.scoped(group.Manager, frontendendpoint.GroupSettings(config.Groups, config.Pages))
	mux.Handle("GET /groups/{group}/settings", settings)
	mux.Handle("POST /groups/{group}/settings", settings)
}
