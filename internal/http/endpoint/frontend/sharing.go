package frontend

import (
	"errors"
	"html/template"
	"net/http"
	"strings"

	"github.com/containeroo/echo/internal/group"
	statusendpoint "github.com/containeroo/echo/internal/http/endpoint/status"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/internal/status"
)

// sharing groups the browser dependencies for an independently deployed status listener.
type sharing struct {
	// baseURL includes the external origin and route prefix.
	baseURL string
	// publisher manages group-scoped sharing decisions.
	publisher status.Publisher
	// reader loads public badge previews.
	reader status.Reader
}

// newSharing enables the tab by URL alone and rejects incomplete wiring at startup.
func (cfg PagesConfig) newSharing() (*sharing, error) {
	if cfg.StatusPublicURL == "" {
		return nil, nil
	}

	if cfg.Publisher == nil || cfg.StatusReader == nil {
		return nil, errors.New("status sharing requires a publisher and a status reader")
	}

	return &sharing{
		baseURL:   pagePublicURL(cfg.StatusPublicURL, cfg.Prefix),
		publisher: cfg.Publisher,
		reader:    cfg.StatusReader,
	}, nil
}

// sharingView prepares links and local previews without contacting the public listener.
type sharingView struct {
	status.Settings
	// Page is the individual signal's public URL.
	Page string
	// GroupPage is present only for listed signals.
	GroupPage string
	// Badges provides the supported embed formats.
	Badges []badgeLink
}

// badgeLink holds the presentation data for one embeddable badge.
type badgeLink struct {
	// Name identifies the metric in the sharing panel.
	Name string
	// URL is the external SVG address.
	URL string
	// Draft is the editable inline version of this badge.
	Draft statusendpoint.BadgeDesign
	// Preview is a local copy of the rendered badge.
	Preview template.URL
}

// loadSharing resolves publication settings under the manager's live group membership.
func (p *Pages) loadSharing(w http.ResponseWriter, r *http.Request, data *historyData, repo signal.HistoryRepository) bool {
	if !data.SharingEnabled {
		http.NotFound(w, r)
		return false
	}

	id := data.HistorySignal.ID
	settings, err := p.sharing.publisher.Publication(r.Context(), id)
	if errors.Is(err, group.ErrForbidden) {
		p.Problem(r, w, http.StatusForbidden, "Access denied.")
		return false
	}
	if err != nil {
		p.failure(r, w, err, "Unable to load sharing settings.")
		return false
	}

	data.Sharing.Settings = settings
	if settings.Visibility == status.Private {
		// Private signals have no public key. Use the authorized overview for the draft.
		item := status.Summary{Label: "Public label", State: string(data.HistorySignal.Status)}
		coverage, err := repo.Availability(r.Context(), id)
		if err == nil && coverage.Measured() {
			item.Availability = &coverage.Percent
		}
		data.Sharing.setBadges("", item)
		return true
	}

	item, err := p.sharing.reader.Lookup(r.Context(), settings.Key, true)
	// A failed preview must never prevent a manager from revoking the links.
	if err == nil {
		data.Sharing.addLinks(p.sharing.baseURL, item)
	}
	return true
}

// addLinks builds the page links and the corresponding previews for a published signal.
func (v *sharingView) addLinks(base string, item status.Summary) {
	v.Page = base + "/signals/" + v.Key
	if v.Visibility == status.Public {
		v.GroupPage = base + "/groups/" + v.GroupKey
	}
	v.setBadges(base, item)
}

// setBadges uses one design per metric for both the draft and the published preview.
func (v *sharingView) setBadges(base string, item status.Summary) {
	link := func(name string, kind statusendpoint.BadgeKind) badgeLink {
		badge := badgeLink{Name: name, Draft: kind.Design(item)}
		if v.Key == "" {
			return badge
		}

		badge.URL = base + "/badges/" + v.Key + "/" + string(kind)
		if preview, err := badge.Draft.Preview(); err == nil {
			badge.Preview = preview
		}
		return badge
	}

	v.Badges = []badgeLink{
		link("Status", statusendpoint.StateBadge),
		link("Availability", statusendpoint.AvailabilityBadge),
	}
}

// SaveSharing applies a manager's explicit selection to the immutable scoped signal ID.
func SaveSharing(repo signal.SignalQueries, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p.sharing == nil {
			http.NotFound(w, r)
			return
		}
		if err := parseForm(w, r, maxFormBodySize); err != nil {
			finishGroupMutation(p, w, r, signal.ErrInvalid, "")
			return
		}

		record, err := repo.SignalByPath(r.Context(), r.PathValue("id"))
		if err != nil {
			finishGroupMutation(p, w, r, err, "")
			return
		}

		settings := status.Settings{
			Visibility: status.Visibility(r.PostForm.Get("visibility")),
			Label:      strings.TrimSpace(r.PostForm.Get("label")),
		}
		action := r.PostForm.Get("action")
		if action == "remove" {
			settings = status.Settings{Visibility: status.Private}
		}

		if message := settings.LabelError(); message != "" {
			p.formProblem(r, w, http.StatusBadRequest, message, map[string]string{"label": message})
			return
		}

		rotate := action == "rotate"
		err = p.sharing.publisher.SetPublication(r.Context(), record.ID, settings, rotate)
		finishGroupMutation(p, w, r, err, scopePath(r)+"/signals/"+record.PathIdentifier()+"?tab=sharing")
	}
}
