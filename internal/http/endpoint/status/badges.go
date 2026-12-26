package status

import (
	"context"
	"net/http"

	"github.com/containeroo/echo/internal/http/badge"
	"github.com/containeroo/echo/internal/status"
)

// StatusBadge validates the resource before querying the public projection.
func StatusBadge(reader status.Reader) http.HandlerFunc {
	return statusResponse(func(ctx context.Context, w http.ResponseWriter, key, file string) error {
		kind := badge.Kind(file)
		if kind != badge.State && kind != badge.Availability {
			return status.ErrNotFound
		}

		item, err := reader.Lookup(ctx, key, kind == badge.Availability)
		if err != nil {
			return err
		}

		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		w.Header().Set("Cache-Control", statusCachePolicy)
		return kind.Design(item).Render(w)
	})
}
