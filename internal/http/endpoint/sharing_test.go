package endpoint

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/internal/status"
)

func TestSharingPanel(t *testing.T) {
	t.Parallel()
	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)

	data := historyData{
		Page: "signal-detail", DetailTab: "sharing", SharingEnabled: true,
		HistorySignal: &signal.Record{GroupID: "ops", Slug: "daily", Title: "Private name"},
		Sharing:       sharingView{Settings: status.Settings{Key: "link", GroupKey: "listed", Visibility: status.Unlisted, Label: "Backup"}},

		Prefix:    "/echo",
		CanManage: true,
		Theme:     p.catalog[0]}
	data.Sharing.addLinks("https://status.example.org/echo", status.Summary{Label: "Backup", State: "waiting"})

	var body bytes.Buffer
	require.NoError(t, p.templates["signal-detail"].ExecuteTemplate(&body, "base", data))
	assert.NotContains(t, body.String(), "ZgotmplZ")
	assert.NotContains(t, body.String(), "/groups/listed")
	root := parseRenderedHTML(t, body.String())
	for _, badge := range data.Sharing.Badges {
		requireElement(t, root, "img", map[string]string{"src": string(badge.Preview)})
		button := requireElement(t, root, "button", map[string]string{"data-copy": badge.URL, "class": "detail-url-copy"})
		code := requireElement(t, button, "code", nil)
		require.NotNil(t, code.FirstChild)
		assert.Equal(t, badge.URL, code.FirstChild.Data)
	}
	requireElement(t, root, "button", map[string]string{"data-copy": data.Sharing.Page, "class": "detail-url-copy"})
	requireElement(t, root, "a", map[string]string{"href": "?tab=sharing", "aria-current": "page"})
	requireElement(t, root, "button", map[string]string{"data-copy": "[![Status](https://status.example.org/echo/badges/link/status.svg)](https://status.example.org/echo/signals/link)"})
	requireElement(t, root, "button", map[string]string{"data-copy": `<a href="https://status.example.org/echo/signals/link"><img src="https://status.example.org/echo/badges/link/availability.svg" alt="Availability"></a>`})
}

// sharingResources supplies dependencies without performing database work during initialization.
type sharingResources struct {
	status.Publisher
	status.Reader
}

func TestSharingConfiguration(t *testing.T) {
	t.Parallel()

	t.Run("dependencies alone do not enable sharing", func(t *testing.T) {
		t.Parallel()
		cfg := PagesConfig{Prefix: "/echo", Publisher: sharingResources{}, StatusReader: sharingResources{}}
		sharing, err := cfg.newSharing()
		require.NoError(t, err)
		assert.Nil(t, sharing)
	})

	t.Run("server advertises an external status listener", func(t *testing.T) {
		t.Parallel()
		cfg := PagesConfig{Prefix: "/echo", StatusPublicURL: "https://status.example.org", Publisher: sharingResources{}, StatusReader: sharingResources{}}
		sharing, err := cfg.newSharing()
		require.NoError(t, err)
		require.NotNil(t, sharing)
		assert.Equal(t, "https://status.example.org/echo", sharing.baseURL)
	})

	t.Run("incomplete configuration fails startup", func(t *testing.T) {
		t.Parallel()
		cfg := testPagesConfig(t, "/echo", slog.Default(), "")
		cfg.StatusPublicURL = "https://status.example.org"
		cfg.Publisher = sharingResources{}
		_, err := NewPages(cfg)
		require.ErrorContains(t, err, "publisher and a status reader")
	})
}

func TestSharingLabelError(t *testing.T) {
	t.Parallel()

	pages := &Pages{sharing: &sharing{}}
	request := httptest.NewRequest(http.MethodPost, "/groups/ops/signals/backup/sharing", strings.NewReader("visibility=public&label=+++"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-Echo-Form", "1")
	request.SetPathValue("id", "backup")

	response := httptest.NewRecorder()
	SaveSharing(pathFixture{}, pages).ServeHTTP(response, request)

	require.Equal(t, http.StatusBadRequest, response.Code)
	assert.JSONEq(t, `{
 "error":"Enter a public label to share this signal.",
 "problems":{"label":"Enter a public label to share this signal."}
 }`, response.Body.String())
}

// sharingRecorder records exactly what the handler sends to the publication store.
type sharingRecorder struct {
	status.Publisher
	settings status.Settings
	id       string
	rotate   bool
}

// SetPublication records the resolved signal and visibility.
func (s *sharingRecorder) SetPublication(_ context.Context, id string, settings status.Settings, rotate bool) error {
	s.id, s.settings, s.rotate = id, settings, rotate
	return nil
}

func TestRemoveSharing(t *testing.T) {
	t.Parallel()
	publisher := &sharingRecorder{}
	pages := &Pages{sharing: &sharing{publisher: publisher}}
	request := httptest.NewRequest(http.MethodPost, "/groups/ops/signals/backup/sharing", strings.NewReader("action=remove&visibility=public&label="))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.SetPathValue("id", "backup")
	response := httptest.NewRecorder()
	SaveSharing(pathFixture{}, pages).ServeHTTP(response, request)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "uuid", publisher.id)
	assert.Equal(t, status.Settings{Visibility: status.Private}, publisher.settings)
	assert.False(t, publisher.rotate)
}
