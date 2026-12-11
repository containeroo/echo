package endpoint

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type iconReaderFunc func(context.Context, string) ([]byte, string, error)

// ReceiverIcon delegates the icon lookup to the test callback.
func (f iconReaderFunc) ReceiverIcon(ctx context.Context, id string) ([]byte, string, error) {
	return f(ctx, id)
}

func TestReceiverImageDelivery(t *testing.T) {
	t.Parallel()
	t.Run("catalog asset is served without an inline script context", func(t *testing.T) {
		t.Parallel()
		p := &Pages{icons: testIconCatalog(t)}
		r := httptest.NewRequest(http.MethodGet, "/static/icons/slack.svg", nil)
		r.SetPathValue("name", "slack.svg")
		w := httptest.NewRecorder()
		p.CatalogIcon(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, icon.SVGType, w.Header().Get("Content-Type"))
		assert.Contains(t, w.Header().Get("Content-Security-Policy"), "sandbox")
		assert.Equal(t, "attachment", w.Header().Get("Content-Disposition"))
		assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	})
	t.Run("denied images have no body containing image data", func(t *testing.T) {
		t.Parallel()
		reader := iconReaderFunc(func(context.Context, string) ([]byte, string, error) { return nil, "", signal.ErrUnknown })
		w := httptest.NewRecorder()
		ReceiverIcon(reader, &Pages{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/receiver-icons/private", nil))
		assert.Equal(t, http.StatusNotFound, w.Code)
	})
	t.Run("upload endpoint returns a restricted image response", func(t *testing.T) {
		t.Parallel()
		reader := iconReaderFunc(func(_ context.Context, id string) ([]byte, string, error) {
			assert.Equal(t, "receiver-id", id)
			return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"/>`), icon.SVGType, nil
		})
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/receiver-icons/receiver-id", nil)
		r.SetPathValue("id", "receiver-id")
		ReceiverIcon(reader, &Pages{}).ServeHTTP(w, r)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, icon.SVGType, w.Header().Get("Content-Type"))
		assert.Equal(t, "attachment", w.Header().Get("Content-Disposition"))
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
		assert.Equal(t, "same-origin", w.Header().Get("Cross-Origin-Resource-Policy"))
	})
}

func TestReceiverImageURL(t *testing.T) {
	t.Parallel()
	catalog := testIconCatalog(t)
	assert.Equal(t, "/echo/static/icons/slack.svg", receiverImageURL(catalog, "slack", "id", "/echo", "mail"))
	assert.Equal(t, "/echo/receiver-icons/id", receiverImageURL(catalog, icon.Custom, "id", "/echo", "mail"))
	assert.Equal(t, "/echo/static/icons/mail.svg", receiverImageURL(catalog, "removed", "id", "/echo", "mail"))
	assert.Empty(t, receiverImageURL(catalog, "removed", "", "/echo", "unknown"))
}

func TestReceiverFallback(t *testing.T) {
	t.Parallel()

	t.Run("email uses mail artwork", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "mail", receiverFallback(signal.ReceiverEmail))
	})

	t.Run("webhook uses webhook artwork", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "webhook", receiverFallback(signal.ReceiverWebhook))
	})
}
