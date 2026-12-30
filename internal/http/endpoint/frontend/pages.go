// Package endpoint provides Echo HTTP handler factories.
package frontend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/auth"
	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/status"
	presets "github.com/containeroo/echo/templates"
	themes "github.com/containeroo/themekit"
)

// navigationReader loads group navigation and current instance privileges.
type navigationReader interface {
	Groups(context.Context, string) ([]group.Group, error)
	IsAdministrator(context.Context, string) (bool, error)
}

// ThemePreferences is the narrow persistence capability required by page rendering.
type ThemePreferences interface {
	// Theme reads one administrator's saved palette selection.
	Theme(context.Context, string) (string, error)
	// SaveTheme persists a validated palette selection.
	SaveTheme(context.Context, string, string) error
}

// Pages renders server-controlled data into escaped administrator HTML pages.
type Pages struct {
	// systemDashboard controls navigation visibility.
	systemDashboard bool
	// icons is the immutable receiver icon catalog.
	icons *icon.Catalog
	// secrets supplies safe credential metadata for receiver editors.
	secrets secret.MetadataReader
	// publicURL is the browser-visible base URL used for REST API examples.
	publicURL string
	// sharing is present only when the server advertises a status URL.
	sharing *sharing
	// pingBase is the public reporting address including the route prefix.
	pingBase string
	// groups provides navigation and live authorization metadata.
	groups navigationReader
	// presets holds the editable notification template catalog.
	presets presets.Catalog
	// version is the immutable build version displayed in the footer.
	version string
	// catalog lists validated palettes available to all accounts.
	catalog []themes.Theme
	// store persists account appearance preferences.
	store ThemePreferences
	// templates contains independent validated template sets keyed by page name.
	templates map[string]*template.Template
	// prefix is the optional application route prefix.
	prefix string
	// mode identifies the configured authentication mechanism.
	mode appkitauth.Mode
	// logger records unexpected rendering and upstream failures.
	logger *slog.Logger
}

// PagesConfig contains startup-loaded presentation assets and their dependencies.
type PagesConfig struct {
	// PingHistoryLimit supplies the schedule editor with the configured capacity.
	PingHistoryLimit int
	// SystemDashboard enables the system navigation entry.
	SystemDashboard bool
	// Assets contains the embedded HTML templates.
	Assets fs.FS
	// Prefix is the optional application route prefix.
	Prefix string
	// PublicURL is the browser-visible base URL.
	PublicURL string
	// Publisher persists explicit sharing decisions.
	Publisher status.Publisher
	// StatusReader supplies the anonymous projection for previews.
	StatusReader status.Reader
	// StatusPublicURL enables sharing controls on the application listener.
	StatusPublicURL string
	// IngestionPublicURL is the external reporting address.
	IngestionPublicURL string
	// Mode selects the authentication mechanism.
	Mode appkitauth.Mode
	// Logger records rendering failures.
	Logger *slog.Logger
	// Store persists appearance preferences.
	Store ThemePreferences
	// Groups supplies navigation and authorization metadata.
	Groups navigationReader
	// Secrets supplies credential metadata for receiver editors.
	Secrets secret.MetadataReader
	// Themes contains the available validated palettes.
	Themes []themes.Theme
	// Presets contains validated notification presets.
	Presets presets.Catalog
	// Icons holds the startup-loaded artwork.
	Icons *icon.Catalog
	// Version is the build version displayed in the footer.
	Version string
}

// NewPages parses HTML templates and binds their startup dependencies.
func NewPages(cfg PagesConfig) (*Pages, error) {
	if err := validatePagesConfig(cfg); err != nil {
		return nil, err
	}

	templates, err := parseTemplates(cfg.Assets, template.FuncMap{
		"pingHistoryLimit":     func() int { return cfg.PingHistoryLimit },
		"copyURL":              newCopyURL,
		"pingSnippets":         pingSnippets,
		"apiSnippets":          apiSnippets,
		"fmtTime":              formatTime,
		"elapsedRuntime":       elapsedRuntime,
		"compactDuration":      compactDuration,
		"maintenanceDuration":  maintenanceDuration,
		"pingOffset":           pingOffset,
		"availabilityDuration": availabilityDuration,
		"availabilityPercent":  func(value float64) string { return fmt.Sprintf("%.2f%%", value) },
		"contains":             slices.Contains[[]string, string],
		"join":                 strings.Join,
		"groupIcons":           group.IconNames,
		"groupSymbol":          func(id string) groupArtwork { return groupArtwork{ID: id} },
		"groupIcon": func(g group.Group, prefix string) groupArtwork {
			if g.Icon == icon.Custom && g.ID != "" {
				return groupArtwork{ID: icon.Custom, URL: prefix + "/group-icons/" + url.PathEscape(g.ID)}
			}

			id := g.Icon
			if id == "" || !group.BuiltinIcon(id) {
				id = "folder"
			}

			return groupArtwork{ID: id, Color: g.IconColor}
		},
		"receiverIcons":     cfg.Icons.Icons,
		"receiverIconLabel": func(id string) string { return receiverIconLabel(cfg.Icons, id) },
		"receiverImageURL": func(id, receiver, prefix, fallback string) string {
			return receiverImageURL(cfg.Icons, id, receiver, prefix, fallback)
		},
		"receiverFallback": receiverFallback,
	})
	if err != nil {
		return nil, fmt.Errorf("parse HTML templates: %w", err)
	}

	sharing, err := cfg.newSharing()
	if err != nil {
		return nil, err
	}

	return &Pages{
		sharing:         sharing,
		systemDashboard: cfg.SystemDashboard,
		presets:         cfg.Presets,
		icons:           cfg.Icons,
		version:         cfg.Version,
		catalog:         cfg.Themes,
		store:           cfg.Store,
		groups:          cfg.Groups,
		secrets:         cfg.Secrets,
		pingBase:        pagePublicURL(cfg.IngestionPublicURL, cfg.Prefix),
		publicURL:       pagePublicURL(cfg.PublicURL, cfg.Prefix),
		templates:       templates,
		prefix:          cfg.Prefix,
		mode:            cfg.Mode,
		logger:          cfg.Logger,
	}, nil
}

// validatePagesConfig rejects incomplete startup dependencies before parsing templates.
func validatePagesConfig(cfg PagesConfig) error {
	if cfg.Assets == nil || cfg.Logger == nil || cfg.Icons == nil {
		return fmt.Errorf("page assets, logger and icon catalog are required")
	}

	if len(cfg.Themes) == 0 || cfg.Presets == nil {
		return fmt.Errorf("theme and notification preset catalogs are required")
	}

	if cfg.Store == nil || cfg.Groups == nil || cfg.Secrets == nil {
		return fmt.Errorf("page preference, navigation and secret readers are required")
	}

	return nil
}

// pagePublicURL joins the public address and prefix without duplicating the mount path.
func pagePublicURL(publicURL, prefix string) string {
	base := strings.TrimRight(publicURL, "/")
	if prefix != "" && !strings.HasSuffix(base, prefix) {
		base += prefix
	}

	return base
}

// render executes one escaped template and attaches navigation metadata.
func (p *Pages) render(r *http.Request, w http.ResponseWriter, status int, view pageView) {
	data := view.layout()
	data.Theme = p.accountTheme(r.Context(), data.User)
	data.Version = p.version
	data.SystemDashboard = p.systemDashboard
	data.Prefix = p.prefix
	data.PingBase = p.pingBase
	data.APIBase = p.publicURL

	w.Header().Set("Cache-Control", "private, no-store")

	data.Mode = p.mode

	user, _ := auth.CurrentUser(r)

	data.LocalUser = user.Local
	data.Profile = user.Profile
	p.navigation(r, data)

	p.prepareSignalEditor(r, view)

	data.ActiveNav = pageNavigation(view)
	paginate(r, view)

	var body bytes.Buffer // render before writing headers so template errors can still return HTTP 500
	page, ok := p.templates[data.Page]
	if !ok {
		p.logger.Error("unknown HTML page", "page", data.Page)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	if err := page.ExecuteTemplate(&body, "base", view); err != nil {
		p.logger.ErrorContext(r.Context(), "render HTML failed",
			"event", "render_html_failed",
			"page", data.Page,
			"error_kind", security.ErrorKind(err),
		)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)

	if _, err := w.Write(body.Bytes()); err != nil {
		p.logger.DebugContext(r.Context(), "write HTML response",
			"page", data.Page,
			"error_kind", security.ErrorKind(err),
		)
	}
}

// redirect confirms enhanced saves explicitly or sends a prefix-free browser redirect.
func (p *Pages) redirect(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method == http.MethodPost && r.Header.Get("X-Echo-Form") == "1" && r.Header.Get("Accept") == "application/json" {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"redirect": p.prefix + path})
		return
	}
	// The Appkit mount rewrites Location for ordinary browser navigation.
	http.Redirect(w, r, path, http.StatusSeeOther)
}

// currentUser gets the principal already verified by the authenticated-route middleware.
func currentUser(r *http.Request) auth.User {
	user, _ := auth.CurrentUser(r)
	return user
}

// maxFormBodySize limits browser form submissions to 16 KiB.
const maxFormBodySize = 16 * 1024

// parseForm bounds a form using the limit appropriate for its resource.
func parseForm(w http.ResponseWriter, r *http.Request, limit int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	return r.ParseForm()
}

// formatTime presents UTC timestamps with an unambiguous timezone.
func formatTime(value any) string {
	var timestamp time.Time

	switch v := value.(type) {
	case time.Time:
		timestamp = v
	case *time.Time:
		if v != nil {
			timestamp = *v
		}
	}

	if timestamp.IsZero() {
		return "—"
	}

	return timestamp.UTC().Format("2006-01-02 15:04:05 UTC")
}

// elapsedRuntime formats the oldest running execution at the time of the snapshot.
func elapsedRuntime(start *time.Time, observed time.Time) string {
	if start == nil {
		return "—"
	}

	return max(0, observed.Sub(*start)).Round(time.Second).String()
}

// pingOffset expresses a ping time relative to the server's health snapshot.
func pingOffset(delta time.Duration) string {
	if delta > -time.Second && delta < time.Second {
		return "Now"
	}

	elapsed := delta.Abs()
	const day = 24 * time.Hour
	var value string
	switch {
	case elapsed >= day:
		value = fmt.Sprintf("%dd", elapsed/day)
		if hours := elapsed % day / time.Hour; hours > 0 {
			value += fmt.Sprintf(" %dh", hours)
		}
	case elapsed >= time.Hour:
		value = compactDuration(elapsed.Truncate(time.Minute))
	default:
		value = compactDuration(elapsed.Truncate(time.Second))
	}
	if delta < 0 {
		return value + " ago"
	}

	return "In " + value
}

// maintenanceDuration shows whole days without rounding shorter retention periods.
func maintenanceDuration(value time.Duration) string {
	const day = 24 * time.Hour
	if value == day {
		return "1 day"
	}

	if value > day && value%day == 0 {
		return fmt.Sprintf("%d days", value/day)
	}

	return compactDuration(value)
}

// compactDuration omits trailing zero units without rounding the duration.
func compactDuration(value time.Duration) string {
	if value == 0 {
		return "0s"
	}

	// Duration.String includes zero minutes and seconds for whole hours.
	if value%time.Hour == 0 {
		return strings.TrimSuffix(value.String(), "0m0s")
	}

	if value%time.Minute == 0 {
		return strings.TrimSuffix(value.String(), "0s")
	}

	return value.String()
}

// navigation populates group links and current permissions from persisted account state.
func (p *Pages) navigation(r *http.Request, data *layoutData) {
	scope := group.FromContext(r.Context())

	data.GroupID = scope.GroupID
	data.GroupSlug = scope.GroupSlug
	data.Global = scope.Global
	data.ScopePath = scopePath(r)
	if data.User == "" {
		return
	}

	var err error
	data.Admin, err = p.groups.IsAdministrator(r.Context(), data.User)
	if err != nil {
		p.logger.ErrorContext(r.Context(), "load navigation role",
			"event", "navigation_role_failed",
			"error_kind", security.ErrorKind(err),
		)
		return
	}

	data.Groups, err = p.groups.Groups(r.Context(), data.User)
	if err != nil {
		p.logger.ErrorContext(r.Context(), "load navigation groups",
			"event", "navigation_groups_failed",
			"error_kind", security.ErrorKind(err),
		)
		return
	}

	if scope.Global {
		data.CanWrite = data.Admin
		return
	}

	for _, g := range data.Groups {
		if g.ID != scope.GroupID {
			continue
		}
		data.CurrentGroup = g
		data.GroupName = g.Name
		data.GroupManaged = g.Managed
		data.CanWrite = g.Role.Allows(group.Member)
		data.CanManage = g.Role.Allows(group.Manager)
		break
	}
}

// scopePath returns the prefix-free route base of the current resource scope.
func scopePath(r *http.Request) string {
	scope := group.FromContext(r.Context())
	if scope.Global {
		return "/admin"
	}

	if scope.GroupSlug != "" {
		return "/groups/" + scope.GroupSlug
	}

	return ""
}

// signalListPath returns the scoped signal list or the aggregate dashboard.
func signalListPath(r *http.Request) string {
	if group.FromContext(r.Context()).GroupID != "" {
		return scopePath(r) + "/signals"
	}

	return "/"
}
