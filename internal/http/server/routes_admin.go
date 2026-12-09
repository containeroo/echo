package server

import (
	"net/http"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/endpoint"
	"github.com/containeroo/echo/internal/http/middleware"
)

// registerAdminRoutes registers authenticated account, group and instance routes.
func registerAdminRoutes(mux routeRegistrar, config Config) {
	protected := middleware.Authenticate(config.Identity, config.Logger, config.Pages.Problem)
	admin := middleware.RequireAdministrator(config.Groups, config.Pages.Problem)
	scoped := middleware.GroupScope(config.Groups, config.Pages.Problem)
	global := middleware.GlobalScope(config.Groups, config.Pages.Problem)

	mux.Handle("GET /receiver-icons/{id}", protected(middleware.AllGroups(endpoint.ReceiverIcon(config.ReceiverIcons, config.Pages))))

	if config.Tokens != nil {
		mux.Handle("GET /api/docs", protected(endpoint.APIDocs(config.Pages)))

		personal := protected(endpoint.APITokens(config.Tokens, config.Pages, apitoken.Personal))
		groupTokens := protected(scoped(group.Manager, endpoint.APITokens(config.Tokens, config.Pages, apitoken.Group)))
		instance := protected(admin(endpoint.APITokens(config.Tokens, config.Pages, "")))

		mux.Handle("GET /account/api-tokens", personal)
		mux.Handle("POST /account/api-tokens", personal)
		mux.Handle("GET /groups/{group}/settings/api-tokens", groupTokens)
		mux.Handle("POST /groups/{group}/settings/api-tokens", groupTokens)
		mux.Handle("GET /admin/api-tokens", instance)
		mux.Handle("POST /admin/api-tokens", instance)
	}
	mux.Handle("GET /admin/users", protected(admin(endpoint.Users(config.Identity, config.Pages))))
	mux.Handle("POST /admin/users", protected(admin(endpoint.Users(config.Identity, config.Pages))))
	mux.Handle("GET /admin/groups", protected(admin(endpoint.Groups(config.Groups, config.Pages))))
	mux.Handle("POST /admin/groups", protected(admin(endpoint.Groups(config.Groups, config.Pages))))
	mux.Handle("GET /admin/secrets", protected(global(endpoint.Secrets(config.Secrets, config.Pages))))
	mux.Handle("POST /admin/secrets", protected(global(endpoint.Secrets(config.Secrets, config.Pages))))
	mux.Handle("GET /admin/receivers", protected(global(endpoint.Receivers(config.Signals, config.Pages))))
	mux.Handle("GET /admin/receivers/new", protected(global(endpoint.Receivers(config.Signals, config.Pages))))
	mux.Handle("GET /admin/receivers/{id}/edit", protected(global(endpoint.Receivers(config.Signals, config.Pages))))
	mux.Handle("POST /admin/receivers", protected(global(endpoint.SaveReceiver(config.Signals, config.Pages))))
	mux.Handle("POST /admin/receivers/preview", protected(global(http.HandlerFunc(endpoint.ReceiverPreview))))
	mux.Handle("POST /admin/receivers/{id}/test", protected(global(endpoint.TestReceiver(config.TestReceiver, config.Pages))))
	mux.Handle("POST /admin/receivers/delete", protected(global(endpoint.DeleteReceiver(config.Signals, config.Pages))))
	mux.Handle("GET /maintenance", protected(admin(endpoint.Maintenance(config.Maintenance, config.Pages))))
	mux.Handle("POST /maintenance", protected(admin(endpoint.RunMaintenance(config.Maintenance, config.Pages))))

	mux.Handle("POST /preferences/profile", protected(endpoint.SaveProfile(config.Identity, config.Pages)))
	mux.Handle("POST /preferences/theme", protected(http.HandlerFunc(config.Pages.SaveTheme)))
	mux.Handle("GET /preferences", protected(endpoint.Preferences(config.Pages)))
	mux.Handle("GET /account/password", protected(endpoint.PasswordPage(config.Identity, config.Pages)))
	mux.Handle("POST /account/password", protected(endpoint.ChangePassword(config.Identity, config.Pages)))
	mux.Handle("POST /logout", protected(endpoint.Logout(config.Identity, config.Pages)))

	dashboard := protected(middleware.AllGroups(endpoint.Dashboard(config.Signals, config.Pages)))
	if config.Identity.SetupRequired() {
		dashboard = middleware.RedirectToSetup(config.Identity)(dashboard)
	}
	mux.Handle("GET /{$}", dashboard)
	mux.Handle("GET /history", protected(middleware.AllGroups(endpoint.History(config.Signals, config.Pages))))

	mux.Handle("GET /groups/{group}", protected(scoped(group.Viewer, endpoint.GroupHome(config.Pages))))
	mux.Handle("GET /groups/{group}/signals", protected(scoped(group.Viewer, endpoint.Dashboard(config.Signals, config.Pages))))
	mux.Handle("GET /groups/{group}/history", protected(scoped(group.Viewer, endpoint.History(config.Signals, config.Pages))))
	mux.Handle("GET /groups/{group}/signals/{id}", protected(scoped(group.Viewer, endpoint.SignalDetail(config.Signals, config.Pages))))
	mux.Handle("POST /groups/{group}/history/notifications/{id}/retry", protected(scoped(group.Manager, endpoint.RetryNotification(config.Signals, config.Pages))))
	mux.Handle("GET /groups/{group}/secrets", protected(scoped(group.Member, endpoint.Secrets(config.Secrets, config.Pages))))
	mux.Handle("POST /groups/{group}/secrets", protected(scoped(group.Member, endpoint.Secrets(config.Secrets, config.Pages))))
	mux.Handle("GET /groups/{group}/receivers", protected(scoped(group.Viewer, endpoint.Receivers(config.Signals, config.Pages))))
	mux.Handle("GET /groups/{group}/receivers/new", protected(scoped(group.Member, endpoint.Receivers(config.Signals, config.Pages))))
	mux.Handle("GET /groups/{group}/receivers/{id}/edit", protected(scoped(group.Member, endpoint.Receivers(config.Signals, config.Pages))))
	mux.Handle("GET /groups/{group}/signals/new", protected(scoped(group.Member, endpoint.SignalForm(config.Signals, config.Pages))))
	mux.Handle("GET /groups/{group}/signals/{id}/edit", protected(scoped(group.Member, endpoint.SignalForm(config.Signals, config.Pages))))
	mux.Handle("GET /groups/{group}/signals/preview", protected(scoped(group.Member, http.HandlerFunc(endpoint.CronPreview))))
	mux.Handle("GET /groups/{group}/signals/configure", protected(scoped(group.Member, endpoint.SignalForm(config.Signals, config.Pages))))
	mux.Handle("POST /groups/{group}/signals", protected(scoped(group.Member, endpoint.SaveSignal(config.Signals, config.Pages))))
	mux.Handle("POST /groups/{group}/signals/{id}/pause", protected(scoped(group.Member, endpoint.PauseSignal(config.Signals, config.Pages))))
	mux.Handle("POST /groups/{group}/signals/{id}/resume", protected(scoped(group.Member, endpoint.ResumeSignal(config.Signals, config.Pages))))
	mux.Handle("POST /groups/{group}/signals/delete", protected(scoped(group.Member, endpoint.DeleteSignal(config.Signals, config.Pages))))
	mux.Handle("GET /groups/{group}/signals/move/receivers", protected(scoped(group.Manager, endpoint.MoveSignalReceivers(config.Groups, config.Signals, config.Pages))))
	mux.Handle("POST /groups/{group}/signals/move", protected(scoped(group.Manager, endpoint.MoveSignal(config.Signals, config.Pages))))
	mux.Handle("POST /groups/{group}/receivers", protected(scoped(group.Member, endpoint.SaveReceiver(config.Signals, config.Pages))))
	mux.Handle("POST /groups/{group}/receivers/preview", protected(scoped(group.Member, http.HandlerFunc(endpoint.ReceiverPreview))))
	mux.Handle("POST /groups/{group}/receivers/{id}/test", protected(scoped(group.Member, endpoint.TestReceiver(config.TestReceiver, config.Pages))))
	mux.Handle("POST /groups/{group}/receivers/delete", protected(scoped(group.Member, endpoint.DeleteReceiver(config.Signals, config.Pages))))
	mux.Handle("GET /groups/{group}/settings", protected(scoped(group.Manager, endpoint.GroupSettings(config.Groups, config.Pages))))
	mux.Handle("POST /groups/{group}/settings", protected(scoped(group.Manager, endpoint.GroupSettings(config.Groups, config.Pages))))
}
