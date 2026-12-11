package endpoint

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

// pathFixture provides authorized browser lookups for redirect regression tests.
type pathFixture struct {
	signal.Operations
}

// Signal resolves only the immutable ID, as used by legacy editor query links.
func (pathFixture) Signal(_ context.Context, id string) (signal.Record, error) {
	if id != "uuid" {
		return signal.Record{}, signal.ErrUnknown
	}
	return signal.Record{ID: "uuid", Slug: "backup"}, nil
}

// SignalByPath accepts the browser slug or a legacy ID.
func (f pathFixture) SignalByPath(ctx context.Context, path string) (signal.Record, error) {
	if path == "backup" {
		return f.Signal(ctx, "uuid")
	}
	return f.Signal(ctx, path)
}

// Receiver resolves only the immutable receiver ID.
func (pathFixture) Receiver(_ context.Context, id string) (signal.Receiver, error) {
	if id != "uuid" {
		return signal.Receiver{}, signal.ErrUnknown
	}
	return signal.Receiver{ID: "uuid", Slug: "slack"}, nil
}

// ReceiverByPath accepts the browser slug or a legacy ID.
func (f pathFixture) ReceiverByPath(ctx context.Context, path string) (signal.Receiver, error) {
	if path == "slack" {
		return f.Receiver(ctx, "uuid")
	}
	return f.Receiver(ctx, path)
}

func TestResourcePaths(t *testing.T) {
	t.Parallel()
	pages, err := NewPages(testPagesConfig(t, "", slog.Default(), ""))
	require.NoError(t, err)
	t.Run("legacy signal editor preserves query parameters", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodGet, "/groups/hq/signals/configure?edit=uuid&keep=1", nil)
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{GroupID: "group-id", GroupSlug: "hq"}))
		w := httptest.NewRecorder()
		require.False(t, loadSignalEdit(pathFixture{}, pages, w, r, &signalFormData{}))
		assert.Equal(t, http.StatusSeeOther, w.Code)
		assert.Equal(t, "/groups/hq/signals/backup/edit?keep=1", w.Header().Get("Location"))
	})
	t.Run("canonical signal editor loads saved UUID", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodGet, "/groups/hq/signals/backup/edit", nil)
		r.SetPathValue("id", "backup")
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{GroupID: "group-id", GroupSlug: "hq"}))
		w := httptest.NewRecorder()
		var data signalFormData
		require.True(t, loadSignalEdit(pathFixture{}, pages, w, r, &data))
		require.NotNil(t, data.SignalEdit)
		assert.Equal(t, "uuid", data.SignalEdit.ID)
	})
	t.Run("canonical receiver editor loads saved UUID", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodGet, "/admin/receivers/slack/edit", nil)
		r.SetPathValue("id", "slack")
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{Global: true}))
		w := httptest.NewRecorder()
		var data receiversData
		require.True(t, loadReceiverEdit(pathFixture{}, pages, w, r, &data))
		require.NotNil(t, data.ReceiverEdit)
		assert.Equal(t, "uuid", data.ReceiverEdit.ID)
	})
	t.Run("legacy receiver editor redirects to slug", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodGet, "/admin/receivers?edit=uuid", nil)
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{Global: true}))
		w := httptest.NewRecorder()
		require.False(t, loadReceiverEdit(pathFixture{}, pages, w, r, &receiversData{}))
		assert.Equal(t, http.StatusSeeOther, w.Code)
		assert.Equal(t, "/admin/receivers/slack/edit", w.Header().Get("Location"))
	})
	t.Run("legacy signal creation route preserves query parameters", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodGet, "/groups/hq/signals/configure?keep=1", nil)
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{GroupID: "group-id", GroupSlug: "hq"}))
		w := httptest.NewRecorder()
		var data signalFormData
		require.False(t, loadSignalEdit(pathFixture{}, pages, w, r, &data))
		assert.Nil(t, data.SignalEdit)
		assert.Equal(t, http.StatusSeeOther, w.Code)
		assert.Equal(t, "/groups/hq/signals/new?keep=1", w.Header().Get("Location"))
	})

	t.Run("canonical signal path takes precedence over edit query", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodGet, "/groups/hq/signals/backup/edit?edit=unknown&keep=1", nil)
		r.SetPathValue("id", "backup")
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{GroupID: "group-id", GroupSlug: "hq"}))
		w := httptest.NewRecorder()
		var data signalFormData
		require.False(t, loadSignalEdit(pathFixture{}, pages, w, r, &data))
		assert.Nil(t, data.SignalEdit)
		assert.Equal(t, http.StatusSeeOther, w.Code)
		assert.Equal(t, "/groups/hq/signals/backup/edit?keep=1", w.Header().Get("Location"))
	})

	t.Run("legacy receiver ID path redirects to slug", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodGet, "/admin/receivers/uuid/edit?keep=1", nil)
		r.SetPathValue("id", "uuid")
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{Global: true}))
		w := httptest.NewRecorder()
		var data receiversData
		require.False(t, loadReceiverEdit(pathFixture{}, pages, w, r, &data))
		assert.Nil(t, data.ReceiverEdit)
		assert.Equal(t, http.StatusSeeOther, w.Code)
		assert.Equal(t, "/admin/receivers/slack/edit?keep=1", w.Header().Get("Location"))
	})

	t.Run("new receiver route opens creation editor", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodGet, "/admin/receivers/new", nil)
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{Global: true}))
		w := httptest.NewRecorder()
		var data receiversData
		require.True(t, loadReceiverEdit(pathFixture{}, pages, w, r, &data))
		assert.True(t, data.ReceiverCreate)
		assert.Nil(t, data.ReceiverEdit)
	})
	t.Run("receiver list does not open creation editor", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodGet, "/admin/receivers", nil)
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{Global: true}))
		w := httptest.NewRecorder()
		var data receiversData
		require.True(t, loadReceiverEdit(pathFixture{}, pages, w, r, &data))
		assert.False(t, data.ReceiverCreate)
		assert.Nil(t, data.ReceiverEdit)
	})
	t.Run("unknown signal returns not found", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodGet, "/groups/hq/signals/unknown/edit", nil)
		r.SetPathValue("id", "unknown")
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{GroupID: "group-id", GroupSlug: "hq"}))
		w := httptest.NewRecorder()
		var data signalFormData
		require.False(t, loadSignalEdit(pathFixture{}, pages, w, r, &data))
		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Nil(t, data.SignalEdit)
	})
	t.Run("unknown receiver returns not found", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodGet, "/admin/receivers/unknown/edit", nil)
		r.SetPathValue("id", "unknown")
		r = r.WithContext(group.WithScope(r.Context(), group.Scope{Global: true}))
		w := httptest.NewRecorder()
		var data receiversData
		require.False(t, loadReceiverEdit(pathFixture{}, pages, w, r, &data))
		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Nil(t, data.ReceiverEdit)
	})
	t.Run("automatic alias is requested only on creation", func(t *testing.T) {
		t.Parallel()
		form := url.Values{"title": {"Backup"}, "every": {"1m"}, "grace-period": {"0s"}, "custom_ping": {"on"}, "ping_alias_auto": {"on"}, "ping_alias": {"backup"}}
		repo := &securityRepo{}
		r := httptest.NewRequest(http.MethodPost, "/groups/hq/signals", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		SaveSignal(repo, &Pages{})(w, r)
		require.Equal(t, http.StatusSeeOther, w.Code)
		assert.True(t, repo.record.AutoPingAlias)
		assert.Empty(t, repo.record.PingAlias)
		assert.False(t, automaticPingAlias("uuid", form))
		form.Set("ping_alias_auto", "off")
		assert.False(t, automaticPingAlias("", form))
		form.Set("ping_alias_auto", "fallback")
		assert.False(t, automaticPingAlias("", form))
		form.Del("ping_alias")
		assert.True(t, automaticPingAlias("", form))
		form.Del("custom_ping")
		assert.False(t, automaticPingAlias("", form))
	})
}

func TestSignalInspectionUsesEditor(t *testing.T) {
	t.Parallel()
	p, err := NewPages(testPagesConfig(t, "", slog.Default(), ""))
	require.NoError(t, err)
	r := httptest.NewRequest(http.MethodGet, "/groups/hq/signals/backup/view", nil)
	r.SetPathValue("id", "backup")
	r = r.WithContext(group.WithScope(r.Context(), group.Scope{GroupID: "id", GroupSlug: "hq"}))
	data := signalFormData{}
	require.True(t, loadSignalEdit(pathFixture{}, p, httptest.NewRecorder(), r, &data))
	require.True(t, data.Inspect)
	var html strings.Builder
	require.NoError(t, p.templates["dashboard"].ExecuteTemplate(&html, "signal-editor", data))
	assert.Contains(t, html.String(), "signal-editor-form")
	assert.Contains(t, html.String(), "<fieldset disabled")
	assert.Contains(t, html.String(), "Signal configuration")
	assert.Contains(t, html.String(), `data-open-on-load`)
	assert.NotContains(t, html.String(), "Save changes")
	assert.NotContains(t, html.String(), "delete-signal")
}
