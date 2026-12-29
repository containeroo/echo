package frontend

import (
	"net/http"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
	themes "github.com/containeroo/themekit"
)

// groupArtwork shows an upload or a built-in group symbol.
type groupArtwork struct {
	// ID selects the built-in symbol.
	ID string
	// URL identifies a private upload.
	URL string
	// Color is an optional SVG stroke color.
	Color string
}

// copyURL supplies the visible address and accessible action for a copy button.
type copyURL struct {
	// Label names the clipboard action and fallback dialog.
	Label string
	// URL is displayed and copied verbatim.
	URL string
}

// newCopyURL binds a descriptive action to a complete URL.
func newCopyURL(label, url string) copyURL {
	return copyURL{
		Label: label,
		URL:   url,
	}
}

// pageView gives the renderer access to shared layout fields without unrelated page data.
type pageView interface {
	// layout returns the shared layout to be populated before rendering.
	layout() *layoutData
}

// layoutData contains the shared page shell, scope, navigation and appearance.
type layoutData struct {
	// Lists stores pagination metadata keyed by table name.
	Lists map[string]listPage
	// SystemDashboard indicates whether operational inspection is enabled.
	SystemDashboard bool
	// PingBase is the absolute or prefix-relative base URL for public pings.
	PingBase string
	// APIBase is the external REST API base.
	APIBase string
	// Groups lists the groups visible to the current account.
	Groups []group.Group
	// GroupID identifies the selected group, if any.
	GroupID string
	// GroupSlug is the selected group browser identifier.
	GroupSlug string
	// CurrentGroup supplies the active group artwork.
	CurrentGroup group.Group
	// GroupName is the selected group's display label.
	GroupName string
	// GroupManaged reports whether the selected group is provisioned by YAML.
	GroupManaged bool
	// ScopePath is the prefix-free resource path for the selected scope.
	ScopePath string
	// Admin reports instance-wide administration privileges.
	Admin bool
	// CanWrite reports whether the current scope permits signal or receiver edits.
	CanWrite bool
	// CanManage reports whether the current actor may manage the selected group.
	CanManage bool
	// Global identifies global receiver management.
	Global bool
	// Version identifies the running Web UI build.
	Version string
	// Theme identifies the palette applied to this page.
	Theme themes.Theme
	// Prefix is the application path prefix used by template links and forms.
	Prefix string
	// Title is the browser and page heading.
	Title string
	// Page selects one named template view in the renderer.
	Page string
	// ActiveNav identifies the selected sidebar link.
	ActiveNav string
	// Profile contains the authenticated account presentation fields.
	Profile accounts.Profile
	// User is the authenticated account username.
	User string
	// Mode is the configured browser authentication mechanism.
	Mode appkitauth.Mode
	// Notice is a server-controlled success message.
	Notice string
	// Error is a safe operator-facing error message.
	Error string
	// LocalUser permits local account actions only for local sessions.
	LocalUser bool
}

// layout returns the shared data populated by the renderer.
func (d *layoutData) layout() *layoutData { return d }

// GroupPath returns a prefix-free browser route using the visible group's slug.
func (d layoutData) GroupPath(id string) string {
	if d.GroupID == id && d.GroupSlug != "" {
		return "/groups/" + d.GroupSlug
	}

	for _, g := range d.Groups {
		if g.ID == id {
			return "/groups/" + g.Slug
		}
	}

	return ""
}

// dashboardData contains data for the signal dashboard.
type dashboardData struct {
	// Counts covers the whole authorized dashboard.
	Counts map[string]int
	// LabelOptions pools labels across pages.
	LabelOptions map[string]string
	layoutData
	// Signals lists the signal records displayed by a page.
	Signals []signal.Record
	// SignalEditor opens the signal configuration dialog over the list.
	SignalEditor *signalFormData
}

// MoveGroups returns eligible destinations for the current dashboard.
func (d dashboardData) MoveGroups() []group.Group {
	if !d.CanManage {
		return nil
	}

	return moveDestinations(d.Groups, d.GroupID)
}

// receiversData contains data for the receiver list and editor.
type receiversData struct {
	// Detail identifies the receiver shown outside the editor.
	Detail *signal.ReceiverMetadata
	// DetailTab selects the receiver overview, assignments or delivery activity.
	DetailTab string
	// LinkedSignals lists visible assignments, including muted signals.
	LinkedSignals []signal.Record
	// LastDelivery holds the most recently updated notification.
	LastDelivery *signal.HistoryEntry
	// Timeline holds the requested page of delivery activity.
	Timeline signal.HistoryPage
	// Older indicates that the activity page follows a cursor.
	Older bool
	// ReturnToDetail restores the receiver page when its editor closes.
	ReturnToDetail bool
	// Inspect opens the existing receiver editor in read-only mode.
	Inspect bool
	// ShowSettings permits rendering the filtered delivery settings.
	ShowSettings bool
	layoutData
	// Receivers lists the receiver definitions displayed by a page.
	Receivers []signal.ReceiverMetadata
	// ReceiverEdit holds the selected receiver and its settings, if any.
	ReceiverEdit *signal.Receiver
	// ReceiverCreate opens the creation dialog on its dedicated route.
	ReceiverCreate bool
	// Secrets contains only scope-local credential metadata, never resolved values.
	Secrets []secret.Entry
	// Presets lists available receiver template presets.
	Presets presets.Catalog
}

// signalFormData contains data for the signal editor.
type signalFormData struct {
	// scope retains the authorized editor scope when the background is the aggregate dashboard.
	scope group.Scope
	// Inspect presents the signal settings without mutation controls.
	Inspect bool
	layoutData
	// Receivers lists the receiver definitions displayed by a page.
	Receivers []signal.ReceiverMetadata
	// SignalEdit holds the signal selected for editing, if any.
	SignalEdit *signal.Record
	// ReturnPath identifies the originating, prefix-free list or monitoring page.
	ReturnPath string
	// ReturnQuery carries the selected monitoring tab and its filters on save.
	ReturnQuery string
	// ForMove selects receiver choices for a transfer without mute controls.
	ForMove bool
	// MoveGroups lists groups eligible for signal transfer.
	MoveGroups []group.Group
}

// historyData contains data for the history and signal overview.
type historyData struct {
	// SharingEnabled controls visibility of the manager-only sharing tab.
	SharingEnabled bool
	// Sharing contains publication links only on the sharing tab.
	Sharing sharingView
	layoutData
	// Signals lists the signal records displayed by a page.
	Signals []signal.Record
	// HistorySignal identifies a selected or detailed signal.
	HistorySignal *signal.Record
	// Period keeps a quick range relative across refreshes.
	Period string
	// HistoryQuery preserves the current filters.
	HistoryQuery signal.HistoryQuery
	// Timeline contains the selected page of operational history.
	Timeline signal.HistoryPage
	// HistoryNewest links to the latest matching entries.
	HistoryNewest string
	// HistoryOlder links to the next page of matching entries.
	HistoryOlder string
	// SignalEditor opens signal configuration over the selected monitoring tab.
	SignalEditor *signalFormData
	// EditorQuery preserves the selected monitoring tab and filters in editor links.
	EditorQuery string
	// DetailTab selects the visible signal detail section.
	DetailTab string
	// Availability contains observed monitoring coverage for the signal overview.
	Availability signal.Availability
	// MetricCharts is populated only on the signal metrics tab.
	MetricCharts []metricChart
	// Executions contains the selected rolling window of run history and runtime statistics.
	Executions executionHistoryView
}

// secretsData contains data for the secret management.
type secretsData struct {
	layoutData
	// Secrets contains only scope-local credential metadata, never resolved values.
	Secrets []secret.Entry
}

// groupsData contains data for the instance group management.
type groupsData struct {
	layoutData
	// ManagedGroups lists the groups shown in instance administration.
	ManagedGroups []group.Group
}

// groupSettingsData contains data for the group membership settings.
type groupSettingsData struct {
	layoutData
	// Members lists the selected group's memberships.
	Members []group.Membership
}

// usersData contains data for the account administration.
type usersData struct {
	// AccountNames keeps identity mapping choices independent of user pagination.
	AccountNames []string
	layoutData
	// Users lists administrator accounts on the administration page.
	Users []accounts.LocalUser
	// Links shows the verified identities assigned to accounts.
	Links []accounts.IdentityLink
	// Pending contains verified subjects awaiting a local account assignment.
	Pending []string
	// LocalLoginEnabled permits creation of local password accounts.
	LocalLoginEnabled bool
	// RegistrationEnabled indicates whether external accounts are automatically provisioned.
	RegistrationEnabled bool
}

// maintenanceData contains data for the maintenance status.
type maintenanceData struct {
	layoutData
	// Maintenance contains persisted database housekeeping status.
	Maintenance maintenance.Status
	// Storage is absent when database statistics are unavailable.
	Storage *maintenance.Storage
}

// tokenData contains data for the API token management.
type tokenData struct {
	layoutData
	// APITokens contains safe machine credential metadata.
	APITokens []apitoken.Entry
	// TokenKind selects the browser management scope; AllKinds means instance oversight.
	TokenKind apitoken.Kind
	// TokenPath identifies the browser management route.
	TokenPath string
	// NewAPIToken contains a newly generated credential for one response only.
	NewAPIToken string
	// TokenName displays the newly created credential label.
	TokenName string
}

// pingTokenData contains data for the one-time ping token display.
type pingTokenData struct {
	layoutData
	// PingToken is displayed only in the response to a successful token creation or rotation.
	PingToken string
	// ReturnPath identifies the prefix-free destination after acknowledgement.
	ReturnPath string
}

// preferencesData contains data for the account preferences.
type preferencesData struct {
	layoutData
	// Themes lists choices for the preferences form.
	Themes []themes.Theme
}

// prepareMoveGroups populates transfer destinations after the shared scope is resolved.
func (d *signalFormData) prepareMoveGroups() {
	if d.SignalEdit == nil || d.Inspect || !d.CanManage {
		return
	}

	d.MoveGroups = moveDestinations(d.Groups, d.GroupID)
}

// prepareSignalEditor shares the authorized page shell with its optional modal.
func (p *Pages) prepareSignalEditor(r *http.Request, view pageView) {
	var editor *signalFormData
	switch data := view.(type) {
	case *dashboardData:
		editor = data.SignalEditor
	case *historyData:
		editor = data.SignalEditor
	}

	if editor == nil {
		return
	}

	editor.layoutData = *view.layout()
	if editor.scope.GroupID != "" && editor.scope.GroupID != editor.GroupID {
		p.navigation(r.WithContext(group.WithScope(r.Context(), editor.scope)), &editor.layoutData)
	}

	editor.prepareMoveGroups()
}
