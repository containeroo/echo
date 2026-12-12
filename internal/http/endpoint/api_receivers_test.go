package endpoint

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReceiverAPIView(t *testing.T) {
	t.Parallel()

	t.Run("receiver response omits all delivery settings", func(t *testing.T) {
		t.Parallel()

		r := signal.ReceiverMetadata{Name: "Slack", Slug: "slack"}
		encoded, err := json.Marshal(receiverView(r))
		require.NoError(t, err)
		assert.NotContains(t, string(encoded), "private")
		assert.NotContains(t, string(encoded), "settings")

		expectedJSON := `{"id":"","slug":"slack","group_id":"","global":true,"name":"Slack","description":"","kind":"","icon":"","skip_missing":false,"skip_restored":false}`
		assert.JSONEq(t, expectedJSON, string(encoded))
	})
}

func TestReceiverSettingsInput(t *testing.T) {
	t.Parallel()

	t.Run("accepts typed response rules and custom variables", func(t *testing.T) {
		t.Parallel()

		var input receiverSettingsInput
		decodeErr := json.Unmarshal(
			[]byte(`{"title":"{{ .SignalTitle }}","vars":{"channel":"C123"},"response":{"json":{"pointer":"/ok","equals":true,"error_pointer":"/error"}}}`),
			&input,
		)
		require.NoError(t, decodeErr)
		assert.Equal(t, "C123", input.Vars["channel"])
		assert.Equal(t, "{{ .SignalTitle }}", input.Title)
		require.NoError(t, input.Response.Rule().Evaluate(200, []byte(`{"ok":true}`)))
		require.Error(t, input.Response.Rule().Evaluate(200, []byte(`{"ok":false}`)))
	})
}

// apiReceiverFixture captures receiver metadata reads and full configuration writes.
type apiReceiverFixture struct {
	apiOperations
	rows   []signal.ReceiverMetadata
	record signal.Receiver
	id     string
	err    error
}

func (f *apiReceiverFixture) Receivers(context.Context) ([]signal.ReceiverMetadata, error) {
	return f.rows, f.err
}

func (f *apiReceiverFixture) ReceiverMetadata(_ context.Context, id string) (signal.ReceiverMetadata, error) {
	f.id = id
	if len(f.rows) == 0 {
		return signal.ReceiverMetadata{}, f.err
	}
	return f.rows[0], f.err
}

func (f *apiReceiverFixture) SaveReceiver(_ context.Context, r signal.Receiver) (string, error) {
	f.record = r
	return "receiver-id", f.err
}

func (f *apiReceiverFixture) DeleteReceiver(_ context.Context, id string) error {
	f.id = id
	return f.err
}
func TestReceiverAPI(t *testing.T) {
	t.Parallel()

	t.Run("list returns safe receiver metadata", func(t *testing.T) {
		t.Parallel()
		f := &apiReceiverFixture{rows: []signal.ReceiverMetadata{{
			ID:   "receiver-id",
			Slug: "ops",
			Name: "Ops",
			Kind: signal.ReceiverWebhook,
		}}}
		w := httptest.NewRecorder()
		API{Signals: f}.ListReceivers(w, apiResourceRequest(http.MethodGet, "", "", ""))
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `[{"id":"receiver-id","slug":"ops","group_id":"","global":true,"name":"Ops","description":"","kind":"webhook","icon":"","skip_missing":false,"skip_restored":false}]`, w.Body.String())
	})

	t.Run("empty list is an array", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		API{Signals: &apiReceiverFixture{}}.ListReceivers(w, apiResourceRequest(http.MethodGet, "", "", ""))
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `[]`, w.Body.String())
	})
	t.Run("get uses metadata capability", func(t *testing.T) {
		t.Parallel()

		f := &apiReceiverFixture{rows: []signal.ReceiverMetadata{{ID: "receiver-id", Name: "Operations"}}}
		w := httptest.NewRecorder()
		API{Signals: f}.GetReceiver(w, apiResourceRequest(http.MethodGet, "", "id", "receiver-id"))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "receiver-id", f.id)
		assert.NotContains(t, w.Body.String(), "settings")
		assert.Contains(t, w.Body.String(), "Operations")
	})
	t.Run("create passes settings but returns only ID", func(t *testing.T) {
		t.Parallel()

		f := &apiReceiverFixture{}
		w := httptest.NewRecorder()
		body := `{"name":"Operations","kind":"webhook","settings":{"url":"https://example.test/hook","headers":{"Authorization":"Bearer private"}}}`
		API{Signals: f, Logger: slog.Default()}.SaveReceiver(w, apiResourceRequest(http.MethodPost, body, "", ""))
		require.Equal(t, http.StatusCreated, w.Code)
		assert.JSONEq(t, `{"id":"receiver-id"}`, w.Body.String())
		assert.Empty(t, f.record.ID)
		assert.Equal(t, "Operations", f.record.Name)
		assert.Equal(t, "https://example.test/hook", f.record.Settings.URL)
		assert.Equal(t, "Bearer private", f.record.Settings.Headers["Authorization"])
	})
	t.Run("replacement preserves requested signing key", func(t *testing.T) {
		t.Parallel()

		f := &apiReceiverFixture{}
		w := httptest.NewRecorder()
		API{Signals: f, Logger: slog.Default()}.SaveReceiver(w, apiResourceRequest(http.MethodPut, `{"name":"Operations","kind":"webhook","keep_signing_key":true}`, "id", "receiver-id"))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "receiver-id", f.record.ID)
		assert.True(t, f.record.KeepSigningKey)
	})
	t.Run("malformed input never reaches storage", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		API{}.SaveReceiver(w, apiResourceRequest(http.MethodPost, `{"settings":{"unknown":true}}`, "", ""))
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
	t.Run("delete forwards target", func(t *testing.T) {
		t.Parallel()

		f := &apiReceiverFixture{}
		w := httptest.NewRecorder()
		API{Signals: f, Logger: slog.Default()}.DeleteReceiver(w, apiResourceRequest(http.MethodDelete, "", "id", "receiver-id"))
		require.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, "receiver-id", f.id)
	})
	t.Run("delete respects repository refusal", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		API{Signals: &apiReceiverFixture{err: group.ErrForbidden}}.DeleteReceiver(w, apiResourceRequest(http.MethodDelete, "", "id", "receiver-id"))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
}
