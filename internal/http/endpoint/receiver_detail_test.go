package endpoint

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// detailReceiverFixture tracks whether inspection requests access to private settings.
type detailReceiverFixture struct {
	editor      bool
	reads       int
	settingsErr error
}

func (f *detailReceiverFixture) Receivers(context.Context) ([]signal.ReceiverMetadata, error) {
	return nil, nil
}

func (f *detailReceiverFixture) ReceiverMetadata(context.Context, string) (signal.ReceiverMetadata, error) {
	return signal.ReceiverMetadata{ID: "ops", Name: "Operations", Kind: signal.ReceiverWebhook, Managed: true, CanEdit: f.editor}, nil
}

func (f *detailReceiverFixture) Receiver(context.Context, string) (signal.Receiver, error) {
	f.reads++
	if f.settingsErr != nil {
		return signal.Receiver{}, f.settingsErr
	}
	return signal.Receiver{Settings: signal.ReceiverSettings{
		Method:     "PATCH",
		Headers:    map[string]string{"Authorization": "private-header"},
		SigningKey: "private-signing-key",
		URL:        "https://example.org/private-webhook",
	}}, nil
}

func TestReceiverDetail(t *testing.T) {
	t.Parallel()
	p, err := NewPages(testPagesConfig(t, "", slog.Default(), ""))
	require.NoError(t, err)

	render := func(t *testing.T, f *detailReceiverFixture) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/groups/hq/receivers/ops", nil)
		r.SetPathValue("id", "ops")
		w := httptest.NewRecorder()
		ReceiverDetail(f, p)(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		return w.Body.String()
	}

	t.Run("viewer reads managed metadata without loading settings", func(t *testing.T) {
		f := &detailReceiverFixture{}
		html := render(t, f)
		assert.Contains(t, html, "Managed by configuration")
		assert.Contains(t, html, "Operations")
		assert.Contains(t, html, "inspection-fields")
		assert.NotContains(t, html, ">Save changes</button>")
		assert.NotContains(t, html, "HTTP method")
		assert.Zero(t, f.reads)
	})

	t.Run("editor sees header names without stored credentials", func(t *testing.T) {
		f := &detailReceiverFixture{editor: true}
		html := render(t, f)
		assert.Equal(t, 1, f.reads)
		assert.Contains(t, html, "Authorization")
		assert.Contains(t, html, "PATCH")
		assert.NotContains(t, html, "private-header")
		assert.NotContains(t, html, "private-webhook")
		assert.NotContains(t, html, "private-signing-key")
	})
}

func TestLoadInspectionSettings(t *testing.T) {
	t.Parallel()

	t.Run("revoked access leaves settings hidden", func(t *testing.T) {
		t.Parallel()
		f := &detailReceiverFixture{editor: true, settingsErr: group.ErrForbidden}
		data := receiversData{ReceiverEdit: &signal.Receiver{}}
		receiver := signal.ReceiverMetadata{ID: "ops", CanEdit: true}
		require.NoError(t, loadInspectionSettings(t.Context(), f, receiver, &data))
		assert.Equal(t, 1, f.reads)
		assert.False(t, data.ShowSettings)
		assert.Empty(t, data.ReceiverEdit.Settings)
	})

	t.Run("unexpected storage error is returned", func(t *testing.T) {
		t.Parallel()
		failure := errors.New("storage unavailable")
		f := &detailReceiverFixture{editor: true, settingsErr: failure}
		data := receiversData{ReceiverEdit: &signal.Receiver{}}
		receiver := signal.ReceiverMetadata{ID: "ops", CanEdit: true}
		require.ErrorIs(t, loadInspectionSettings(t.Context(), f, receiver, &data), failure)
		assert.False(t, data.ShowSettings)
	})
}
