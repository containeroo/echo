package frontend

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSignalEditorQuery(t *testing.T) {
	t.Parallel()

	t.Run("execution window", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "?runs=7d&tab=executions", signalEditorQuery(url.Values{
			"tab": {"executions"}, "runs": {"7d"}, "q": {"ignored"},
		}))
	})
	t.Run("activity filters", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "?kind=ping&q=disk+full&tab=activity", signalEditorQuery(url.Values{
			"tab": {"activity"}, "kind": {"ping"}, "q": {"disk full"}, "runs": {"7d"},
		}))
	})
	t.Run("overview ignores other parameters", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "?tab=overview", signalEditorQuery(url.Values{
			"tab": {"overview"}, "return": {"https://example.org"},
		}))
	})
	t.Run("unknown tab returns to list", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, signalEditorQuery(url.Values{"tab": {"invalid"}}))
	})
}

func TestSignalEditorDestination(t *testing.T) {
	t.Parallel()

	request := func(path string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, path, nil)
		return r.WithContext(group.WithScope(r.Context(), group.Scope{GroupID: "id", GroupSlug: "hq"}))
	}
	t.Run("monitoring page", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/groups/hq/signals/backup?runs=7d&tab=executions", signalEditorDestination(request("/groups/hq/signals?tab=executions&runs=7d"), "backup"))
	})
	t.Run("aggregate dashboard", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/", signalEditorDestination(request("/groups/hq/signals?from=all"), "uuid"))
	})
	t.Run("no arbitrary redirect", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/groups/hq/signals", signalEditorDestination(request("/groups/hq/signals?return=https://example.org"), "uuid"))
	})
}

// signalEditorFixture provides the same scoped reads as the editor and its background.
type signalEditorFixture struct {
	// pathFixture resolves the test signal by its immutable ID or browser slug.
	pathFixture
	// readScope captures the scope used to populate the background dashboard.
	readScope group.Scope
}

func (f *signalEditorFixture) Receivers(context.Context) ([]signal.ReceiverMetadata, error) {
	return nil, nil
}

func (f *signalEditorFixture) Signals(ctx context.Context) ([]signal.Record, error) {
	f.readScope = group.FromContext(ctx)
	return nil, nil
}

func (f *signalEditorFixture) Availability(context.Context, string) (signal.Availability, error) {
	return signal.Availability{}, nil
}

func (f *signalEditorFixture) ActivityCounts(context.Context, string, signal.ActivityWindow) (signal.ActivityCounts, error) {
	return signal.ActivityCounts{}, nil
}

func TestSignalEditorPages(t *testing.T) {
	t.Parallel()

	t.Run("new signal opens over group list", func(t *testing.T) {
		t.Parallel()
		p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
		require.NoError(t, err)
		repo := &signalEditorFixture{}
		r := httptest.NewRequest(http.MethodGet, "/groups/hq/signals/new", nil)
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{Actor: "alice", GroupID: "id", GroupSlug: "hq"}))
		w := httptest.NewRecorder()
		SignalForm(repo, p)(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "page-dashboard")
		assert.Contains(t, w.Body.String(), `data-dialog-return="/echo/groups/hq/signals"`)
		assert.Equal(t, "id", repo.readScope.GroupID)
	})

	t.Run("aggregate list keeps the scoped form", func(t *testing.T) {
		t.Parallel()
		p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
		require.NoError(t, err)
		repo := &signalEditorFixture{}
		r := httptest.NewRequest(http.MethodGet, "/groups/hq/signals/backup/edit?from=all", nil)
		r.SetPathValue("id", "backup")
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{Actor: "alice", GroupID: "id", GroupSlug: "hq"}))
		w := httptest.NewRecorder()
		SignalForm(repo, p)(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), `data-dialog-return="/echo/"`)
		assert.Contains(t, w.Body.String(), `action="/echo/groups/hq/signals?from=all"`)
		assert.Equal(t, group.Scope{Actor: "alice"}, repo.readScope)
	})

	t.Run("read only modal over monitoring page", func(t *testing.T) {
		t.Parallel()
		p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
		require.NoError(t, err)
		repo := &signalEditorFixture{}
		r := httptest.NewRequest(http.MethodGet, "/groups/hq/signals/backup/view?tab=overview", nil)
		r.SetPathValue("id", "backup")
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{Actor: "alice", GroupID: "id", GroupSlug: "hq"}))
		w := httptest.NewRecorder()
		SignalForm(repo, p)(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		body := w.Body.String()
		assert.Contains(t, body, "page-signal-detail")
		assert.Contains(t, body, `data-dialog-return="/echo/groups/hq/signals/backup?tab=overview"`)
		assert.Contains(t, body, `<fieldset disabled class="inspection-fields">`)
		assert.NotContains(t, body, "Save changes")
	})
}

func TestSignalModalSaveReturnsToMonitoring(t *testing.T) {
	t.Parallel()
	form := url.Values{"id": {"uuid"}, "title": {"Backup"}, "every": {"1h"}, "secure": {"on"}, "token_action": {"generate"}}
	r := httptest.NewRequest(http.MethodPost, "/groups/hq/signals?tab=executions&runs=7d", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Accept", "application/json")
	r.Header.Set("X-Echo-Form", "1")
	r = r.WithContext(group.WithScope(r.Context(), group.Scope{GroupID: "id", GroupSlug: "hq"}))
	w := httptest.NewRecorder()
	SaveSignal(&securityRepo{}, &Pages{prefix: "/echo"})(w, r)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `/echo/groups/hq/signals/backup?runs=7d\u0026tab=executions`)
	assert.Contains(t, w.Body.String(), `"ping_token"`)
}
