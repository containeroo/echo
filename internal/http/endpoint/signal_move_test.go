package endpoint

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// moveGroupFixture exposes the groups visible to a test actor.
type moveGroupFixture struct {
	// Repository supplies unused methods of the group contract.
	group.Repository
	// groups contains the visible group choices.
	groups []group.Group
}

// Groups supplies the group list for the request under test.
func (f moveGroupFixture) Groups(context.Context, string) ([]group.Group, error) {
	return f.groups, nil
}

// Group returns the requested group from the fixture.
func (f moveGroupFixture) Group(_ context.Context, _, id string) (group.Group, error) {
	for _, row := range f.groups {
		if row.ID == id {
			return row, nil
		}
	}
	return group.Group{}, group.ErrNotFound
}

// moveReceiverFixture records metadata lookups and their authorization scope.
type moveReceiverFixture struct {
	// Operations supplies unused methods of the signal contract.
	signal.Operations
	// receivers contains the metadata returned by a lookup.
	receivers []signal.ReceiverMetadata
	// scope records the destination scope passed to the repository.
	scope group.Scope
	// calls counts receiver lookups.
	calls int
}

// Receivers supplies the destinations visible to the handler.
func (f *moveReceiverFixture) Receivers(ctx context.Context) ([]signal.ReceiverMetadata, error) {
	f.scope = group.FromContext(ctx)
	f.calls++
	return f.receivers, nil
}

func TestMoveDestinations(t *testing.T) {
	t.Parallel()

	t.Run("only other managed groups", func(t *testing.T) {
		t.Parallel()
		destination := group.Group{ID: "destination", Role: group.Manager}
		groups := []group.Group{
			{ID: "source", Role: group.Manager},
			{ID: "viewer", Role: group.Viewer},
			{ID: "member", Role: group.Member},
			destination,
		}
		assert.Equal(t, []group.Group{destination}, moveDestinations(groups, "source"))
	})

	t.Run("no destination", func(t *testing.T) {
		t.Parallel()
		groups := []group.Group{{ID: "source", Role: group.Manager}}
		assert.Empty(t, moveDestinations(groups, "source"))
	})
}

func TestMoveSignalReceivers(t *testing.T) {
	t.Parallel()

	p, err := NewPages(testPagesConfig(t, "/hb", slog.Default(), ""))
	require.NoError(t, err)
	groups := moveGroupFixture{groups: []group.Group{
		{ID: "source", Role: group.Manager},
		{ID: "destination", Role: group.Manager},
		{ID: "viewer", Role: group.Viewer},
	}}
	scope := group.Scope{Actor: "admin", GroupID: "source"}

	t.Run("authorized group metadata only", func(t *testing.T) {
		t.Parallel()
		repo := &moveReceiverFixture{receivers: []signal.ReceiverMetadata{
			{
				ID:   "global",
				Name: "Global",
				Kind: signal.ReceiverWebhook,
			},
			{
				ID:      "local",
				Name:    "Destination receiver",
				GroupID: "destination",
				Kind:    signal.ReceiverEmail,
			},
			{
				ID:      "other",
				Name:    "Other",
				GroupID: "other",
				Kind:    signal.ReceiverEmail,
			},
		}}
		r := httptest.NewRequest(http.MethodGet, "/groups/source/signals/move/receivers?destination=destination", nil)
		r = r.WithContext(group.WithScope(r.Context(), scope))
		w := httptest.NewRecorder()
		MoveSignalReceivers(groups, repo, p)(w, r)

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
		assert.Equal(t, "move-receiver-choices", w.Header().Get("X-Echo-Fragment"))
		assert.Equal(t, group.Scope{Actor: "admin", GroupID: "destination"}, repo.scope)
		root := parseRenderedHTML(t, w.Body.String())
		requireElement(t, root, "input", map[string]string{"name": "receiver", "value": "local"})
		assert.NotContains(t, w.Body.String(), `value="global"`)
		assert.NotContains(t, w.Body.String(), `value="other"`)
	})

	t.Run("non-manager destination denied before querying receivers", func(t *testing.T) {
		t.Parallel()
		repo := &moveReceiverFixture{}
		r := httptest.NewRequest(http.MethodGet, "/groups/source/signals/move/receivers?destination=viewer", nil)
		r = r.WithContext(group.WithScope(r.Context(), scope))
		r.Header.Set("Accept", "application/json")
		w := httptest.NewRecorder()
		MoveSignalReceivers(groups, repo, p)(w, r)

		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Zero(t, repo.calls)
		assert.Empty(t, w.Header().Get("X-Echo-Fragment"))
	})

	t.Run("same group denied", func(t *testing.T) {
		t.Parallel()
		repo := &moveReceiverFixture{}
		_, err := moveReceiverChoices(context.Background(), groups, repo, scope, "source")
		require.ErrorIs(t, err, group.ErrForbidden)
		assert.Zero(t, repo.calls)
	})
}

func TestSignalMoveDialog(t *testing.T) {
	t.Parallel()

	p, err := NewPages(testPagesConfig(t, "/hb", slog.Default(), ""))
	require.NoError(t, err)
	data := signalFormData{
		Prefix:    "/hb",
		ScopePath: "/groups/source",
		GroupName: "Source",
		CanManage: true,
		SignalEdit: &signal.Record{
			ID:        "signal",
			Title:     "Backup",
			Receivers: []string{"global"},
		},
		Receivers: []signal.ReceiverMetadata{{
			ID:   "global",
			Name: "Global Slack",
			Kind: signal.ReceiverWebhook,
		}},
	}

	t.Run("no eligible destination", func(t *testing.T) {
		t.Parallel()
		var body bytes.Buffer
		require.NoError(t, p.templates["signal-form"].ExecuteTemplate(&body, "content", data))
		assert.Contains(t, body.String(), "No other eligible groups available.")
		assert.NotContains(t, body.String(), `id="move-signal"`)
	})

	t.Run("eligible destination and retained global receiver", func(t *testing.T) {
		t.Parallel()
		data := data
		data.MoveGroups = []group.Group{{
			ID:   "destination",
			Name: "Destination",
			Role: group.Manager,
		}}
		var body bytes.Buffer
		require.NoError(t, p.templates["signal-form"].ExecuteTemplate(&body, "content", data))
		root := parseRenderedHTML(t, body.String())
		requireElement(t, root, "dialog", map[string]string{"id": "move-signal"})
		requireElement(t, root, "form", map[string]string{"action": "/hb/groups/source/signals/move", "method": "post"})
		assert.Contains(t, body.String(), "Global · Retained")
		assert.Contains(t, body.String(), "Discard unsaved changes")
	})
}
