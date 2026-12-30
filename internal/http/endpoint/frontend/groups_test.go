package frontend

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGroupSettingsIcons(t *testing.T) {
	t.Parallel()
	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)
	g := group.Group{ID: "infra", Name: "Infrastructure", Slug: "infrastructure", Icon: "database", IconColor: "#123456"}
	data := groupSettingsData{
		Title:        "Settings",
		Page:         "group-settings",
		User:         "admin",
		GroupID:      g.ID,
		GroupName:    g.Name,
		GroupSlug:    g.Slug,
		CurrentGroup: g,
		Groups: []group.Group{
			g,
			{ID: "ops", Name: "Operations", Slug: "operations", Icon: "custom"},
		},
		Prefix:    "/echo",
		Theme:     p.catalog[0],
		ScopePath: "/groups/infrastructure",
		Admin:     true,
		CanManage: true,
		CanWrite:  true}

	var body bytes.Buffer
	require.NoError(t, p.templates[data.Page].ExecuteTemplate(&body, "base", data))
	assert.Contains(t, body.String(), `stroke="#123456"`)
	assert.Contains(t, body.String(), `src="/echo/group-icons/ops"`)
	assert.Contains(t, body.String(), `aria-label="Choose group icon"`)

	assert.NotContains(t, body.String(), "/static/icons/")
	assert.NotContains(t, body.String(), "data-icon-search")
	assert.Equal(t, 12, bytes.Count(body.Bytes(), []byte("data-icon-choice=")))
	root := parseRenderedHTML(t, body.String())
	requireElement(t, root, "button", map[string]string{"data-icon-choice": "database", "aria-pressed": "true"})
	requireElement(t, root, "svg", map[string]string{"data-group-symbol": "database", "stroke": "#123456"})

	data.GroupManaged = true
	body.Reset()
	require.NoError(t, p.templates[data.Page].ExecuteTemplate(&body, "base", data))
	assert.NotContains(t, body.String(), `aria-label="Choose group icon"`)
}

func TestReceiverIconChoices(t *testing.T) {
	t.Parallel()
	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)
	var body bytes.Buffer
	require.NoError(t, p.templates["receivers"].ExecuteTemplate(&body, "icon-picker", receiversData{Page: "receivers"}))
	assert.Contains(t, body.String(), `data-icon-choice="slack"`)
	assert.Contains(t, body.String(), "data-icon-search")
	assert.NotContains(t, body.String(), "data-group-symbol")
}

func TestGroupActions(t *testing.T) {
	t.Parallel()
	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)
	data := groupsData{
		Title: "Groups", Page: "groups", User: "admin", Admin: true, Theme: p.catalog[0], Prefix: "/echo",
		ManagedGroups: []group.Group{
			{ID: "infra", Name: "Infrastructure", Slug: "infrastructure", Managed: true},
			{ID: "ops", Name: "Operations", Slug: "operations", Icon: "server", IconColor: "#a54db0"},
		},
	}
	var body bytes.Buffer
	require.NoError(t, p.templates["groups"].ExecuteTemplate(&body, "base", data))
	assert.Equal(t, 1, bytes.Count(body.Bytes(), []byte(`href="/echo/admin/groups"`)))
	assert.NotContains(t, body.String(), "Switch group")
	root := parseRenderedHTML(t, body.String())
	requireElement(t, root, "span", map[string]string{"data-tooltip": "Managed by configuration", "tabindex": "0"})
	requireElement(t, root, "a", map[string]string{"aria-label": "Open Infrastructure", "href": "/echo/groups/infrastructure/signals"})
	requireElement(t, root, "a", map[string]string{"aria-label": "Settings for Infrastructure", "href": "/echo/groups/infrastructure/settings"})
	requireElement(t, root, "button", map[string]string{
		"class":         "row-link danger-link",
		"aria-label":    "Delete Infrastructure",
		"aria-disabled": "true",
		"data-tooltip":  "Managed by configuration",
	})
	assert.NotContains(t, body.String(), "delete-group-infra")
	requireElement(t, root, "button", map[string]string{
		"class":            "row-link danger-link",
		"aria-label":       "Delete Operations",
		"data-open-dialog": "delete-group-ops",
	})
}
