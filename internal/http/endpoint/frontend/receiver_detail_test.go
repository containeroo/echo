package frontend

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
	query       signal.HistoryQuery
	records     []signal.Record
	deliveries  signal.HistoryPage
}

func (f *detailReceiverFixture) History(_ context.Context, q signal.HistoryQuery) (signal.HistoryPage, error) {
	f.query = q
	return f.deliveries, nil
}

func (f *detailReceiverFixture) Signals(context.Context) ([]signal.Record, error) {
	return f.records, nil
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

	render := func(t *testing.T, f *detailReceiverFixture, tab string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/groups/hq/receivers/ops?tab="+tab, nil)
		r.SetPathValue("id", "ops")
		w := httptest.NewRecorder()
		ReceiverDetail(f, p)(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		return w.Body.String()
	}

	t.Run("viewer reads managed metadata without loading settings", func(t *testing.T) {
		f := &detailReceiverFixture{}
		html := render(t, f, "overview")
		assert.Contains(t, html, "Managed by configuration")
		assert.Contains(t, html, "Operations")
		assert.Contains(t, html, "inspection-fields")
		assert.Contains(t, html, `aria-label="Receiver details"`)
		assert.NotContains(t, html, "data-open-on-load")
		assert.NotContains(t, html, "data-test-receiver=")
		assert.NotContains(t, html, ">Save changes</button>")
		assert.NotContains(t, html, "HTTP method")
		assert.NotContains(t, html, "Message templates")
		assert.Zero(t, f.reads)
	})

	t.Run("signals include only current assignments", func(t *testing.T) {
		linked := signal.Record{Slug: "backup", ReceiverBadges: []signal.ReceiverBadge{{ID: "ops", Disabled: true}},
			Title:     "Database backup",
			Receivers: []string{"ops"}}
		unlinked := signal.Record{
			Title: "Unrelated job"}
		f := &detailReceiverFixture{records: []signal.Record{linked, unlinked}}
		html := render(t, f, "signals")
		assert.Contains(t, html, "Database backup")
		assert.Contains(t, html, "Muted")
		assert.NotContains(t, html, "Unrelated job")
	})

	t.Run("activity requests only this receiver's notifications", func(t *testing.T) {
		entry := signal.HistoryEntry{Kind: signal.EventNotification, Status: signal.DeliveryRetrying, Trigger: signal.EventRuntimeWarning, Reason: "HTTP 503"}
		f := &detailReceiverFixture{deliveries: signal.HistoryPage{Entries: []signal.HistoryEntry{entry}}}
		html := render(t, f, "activity")
		assert.Equal(t, "ops", f.query.ReceiverID)
		assert.Equal(t, signal.HistoryNotifications, f.query.Kind)
		assert.Contains(t, html, "Slow execution")
		assert.Contains(t, html, "HTTP 503")
		assert.Zero(t, f.reads)
	})

	t.Run("editor sees header names without stored credentials", func(t *testing.T) {
		f := &detailReceiverFixture{editor: true}
		html := render(t, f, "overview")
		assert.Equal(t, 1, f.reads)
		assert.Contains(t, html, "Authorization")
		assert.Contains(t, html, "PATCH")
		assert.Contains(t, html, "<h2>Webhook connection</h2>")
		assert.Contains(t, html, "<h2>Message templates</h2>")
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
