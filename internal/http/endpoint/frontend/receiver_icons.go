package frontend

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/signal"
)

// ReceiverIconReader exposes only authorized uploaded image bytes, never receiver credentials.
type ReceiverIconReader interface {
	// ReceiverIcon returns the receiver image in the current authenticated browser scope.
	ReceiverIcon(context.Context, string) (data []byte, contentType string, err error)
}

// CatalogIcon serves an exact startup-loaded SVG independently of the web static filesystem.
func (p *Pages) CatalogIcon(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !strings.HasSuffix(name, ".svg") {
		http.NotFound(w, r)
		return
	}

	data, ok := p.icons.Image(strings.TrimSuffix(name, ".svg"))
	if !ok {
		http.NotFound(w, r)
		return
	}

	writeIcon(w, data, icon.SVGType)
}

// GroupIcon serves a group image after checking the current browser account.
func GroupIcon(repo group.Repository, p *Pages) http.HandlerFunc {
	if repo == nil {
		return http.NotFound
	}
	return uploadedIcon(repo.GroupIcon, p)
}

// ReceiverIcon serves one authorized receiver-owned image without loading its settings.
func ReceiverIcon(reader ReceiverIconReader, p *Pages) http.HandlerFunc {
	if reader == nil {
		return http.NotFound
	}
	return uploadedIcon(reader.ReceiverIcon, p)
}

// uploadedIcon isolates uploaded artwork and hides inaccessible resources.
func uploadedIcon(read func(context.Context, string) ([]byte, string, error), p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, contentType, err := read(r.Context(), r.PathValue("id"))
		if errors.Is(err, signal.ErrUnknown) || errors.Is(err, group.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			p.failure(r, w, err, "Unable to load icon.")
			return
		}

		if len(data) == 0 || (contentType != icon.SVGType && contentType != icon.PNGType) {
			http.NotFound(w, r)
			return
		}

		writeIcon(w, data, contentType)
	}
}

// receiverFallback selects the default image for a receiver kind.
func receiverFallback(kind signal.ReceiverKind) string {
	if kind == signal.ReceiverEmail {
		return "mail"
	}
	return "webhook"
}

// receiverImageURL selects the receiver image or its installed fallback without generating HTML.
func receiverImageURL(catalog *icon.Catalog, id, receiver, prefix, fallback string) string {
	if id == icon.Custom && receiver != "" {
		return prefix + "/receiver-icons/" + url.PathEscape(receiver)
	}

	if catalog.Contains(id) {
		return prefix + "/static/icons/" + id + ".svg"
	}

	if catalog.Contains(fallback) {
		return prefix + "/static/icons/" + fallback + ".svg"
	}

	return ""
}

// receiverIconLabel describes a receiver's selection, including non-catalog choices.
func receiverIconLabel(catalog *icon.Catalog, id string) string {
	if id == icon.Custom {
		return "Custom icon"
	}

	if id == "" {
		return "Default icon"
	}

	if label := catalog.Label(id); label != "" {
		return label
	}

	return "Unavailable icon"
}

// writeIcon isolates SVG documents even when opened directly rather than embedded as an image.
func writeIcon(w http.ResponseWriter, data []byte, contentType string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	if contentType == icon.SVGType {
		w.Header().Set("Content-Disposition", "attachment")
	}
	_, _ = w.Write(data)
}
