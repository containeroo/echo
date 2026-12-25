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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// baselineResetFixture records the immutable signal ID sent to the reset operation.
type baselineResetFixture struct {
	pathFixture
	// id records the ID of the last reset request.
	id string
}

func (f *baselineResetFixture) ResetRuntimeBaseline(_ context.Context, id string) error {
	f.id = id
	return nil
}

func TestResetRuntimeBaseline(t *testing.T) {
	t.Parallel()
	pages, err := NewPages(testPagesConfig(t, "", slog.Default(), ""))
	require.NoError(t, err)

	t.Run("confirmed reset resolves slug and keeps the execution window", func(t *testing.T) {
		t.Parallel()
		repo := &baselineResetFixture{}
		w := httptest.NewRecorder()
		r := baselineResetRequest(url.Values{"confirm": {"yes"}, "runs": {"7d"}})
		ResetRuntimeBaseline(repo, pages)(w, r)
		assert.Equal(t, http.StatusSeeOther, w.Code)
		assert.Equal(t, "uuid", repo.id)
		assert.Equal(t, "/groups/hq/signals/backup?runs=7d&tab=executions", w.Header().Get("Location"))
	})
	t.Run("requires confirmation", func(t *testing.T) {
		t.Parallel()
		repo := &baselineResetFixture{}
		w := httptest.NewRecorder()
		ResetRuntimeBaseline(repo, pages)(w, baselineResetRequest(url.Values{}))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Empty(t, repo.id)
	})
	t.Run("rejects unsupported execution range", func(t *testing.T) {
		t.Parallel()
		repo := &baselineResetFixture{}
		w := httptest.NewRecorder()
		ResetRuntimeBaseline(repo, pages)(w, baselineResetRequest(url.Values{"confirm": {"yes"}, "runs": {"invalid"}}))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Empty(t, repo.id)
	})
	t.Run("rejects unknown signal paths", func(t *testing.T) {
		t.Parallel()
		repo := &baselineResetFixture{}
		w := httptest.NewRecorder()
		r := baselineResetRequest(url.Values{"confirm": {"yes"}})
		r.SetPathValue("id", "unknown")
		ResetRuntimeBaseline(repo, pages)(w, r)
		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Empty(t, repo.id)
	})
}

// baselineResetRequest builds a scoped same-origin form submission for the handler tests.
func baselineResetRequest(form url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/groups/hq/signals/backup/reset-runtime-baseline", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("id", "backup")
	return r.WithContext(group.WithScope(r.Context(), group.Scope{GroupID: "group-id", GroupSlug: "hq"}))
}
