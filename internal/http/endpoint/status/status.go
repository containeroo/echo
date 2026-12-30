package status

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"time"
	"uuid"

	"github.com/containeroo/echo/internal/http/badge"
	"github.com/containeroo/echo/internal/status"
	"github.com/containeroo/echo/web"
	"github.com/containeroo/echo/web/static/assets"
)

const (
	// statusRequestTimeout defines the status request timeout.
	statusRequestTimeout = 3 * time.Second
)

// statusCachePolicy limits the time a revoked publication may remain in compliant caches.
const statusCachePolicy = "public, max-age=15, must-revalidate"

// statusIcon embeds the shared favicon without exposing a static asset route.
var statusIcon = badge.SVGDataURL(assets.Icon)

// statusPage renders only the public read model.
var statusPage = newStatusTemplate()

// publicWindow labels the duration measured by the public availability query.
func publicWindow(seconds int64) string {
	const day = 86400
	if seconds == day {
		return "1 day"
	}
	if seconds%day == 0 {
		return fmt.Sprintf("%d days", seconds/day)
	}
	return (time.Duration(seconds) * time.Second).String()
}

// newStatusTemplate inlines the bundled logo without exposing a static file server.
func newStatusTemplate() *template.Template {
	page := template.New("status").Funcs(template.FuncMap{"percentage": badge.Percentage, "window": publicWindow})
	template.Must(page.New("logo").Parse(assets.Logo))
	return template.Must(page.Parse(web.StatusPage))
}

// statusResponse validates the public identifier and bounds database work.
func statusResponse(render func(context.Context, http.ResponseWriter, string, string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.PathValue("key")
		id, err := uuid.Parse(key)
		if err != nil || id.String() != key {
			http.NotFound(w, r)
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), statusRequestTimeout)
		defer cancel()

		err = render(ctx, w, key, r.PathValue("badge"))
		if errors.Is(err, status.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "Status unavailable", http.StatusServiceUnavailable)
		}
	}
}

// StatusPage displays one public or unlisted signal without revealing its group.
func StatusPage(reader status.Reader) http.HandlerFunc {
	return statusResponse(func(ctx context.Context, w http.ResponseWriter, key, _ string) error {
		item, err := reader.Lookup(ctx, key, true)
		if err != nil {
			return err
		}
		return renderStatus(w, []status.Summary{item}, false)
	})
}

// StatusGroup displays only explicitly listed signals in a group.
func StatusGroup(reader status.Reader) http.HandlerFunc {
	return statusResponse(func(ctx context.Context, w http.ResponseWriter, key, _ string) error {
		items, err := reader.Group(ctx, key)
		if err != nil {
			return err
		}
		return renderStatus(w, items, true)
	})
}

// renderStatus separates group navigation from individual availability details.
func renderStatus(w http.ResponseWriter, items []status.Summary, group bool) error {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", statusCachePolicy)
	return statusPage.Execute(w, struct {
		Items   []status.Summary
		Group   bool
		Updated time.Time
		Icon    template.URL
	}{Items: items, Group: group, Updated: time.Now().UTC(), Icon: statusIcon})
}
