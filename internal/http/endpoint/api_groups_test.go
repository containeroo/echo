package endpoint

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/group"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// apiGroupFixture supplies group operations and records the authenticated actor.
type apiGroupFixture struct {
	// Repository supplies the operations outside this fixture.
	group.Repository
	// rows supplies the records returned by the repository.
	rows []group.Group
	// actor records the account performing the operation.
	actor string
	// id records the resource identifier passed to the repository.
	id string
	// name captures the name passed to the repository.
	name string
	// err carries the operation's error for assertions.
	err error
}

// Groups supplies the group list for the request under test.
func (f *apiGroupFixture) Groups(_ context.Context, actor string) ([]group.Group, error) {
	f.actor = actor
	return f.rows, f.err
}

// Group returns the requested group from the fixture.
func (f *apiGroupFixture) Group(_ context.Context, actor, id string) (group.Group, error) {
	f.actor, f.id = actor, id
	if len(f.rows) == 0 {
		return group.Group{}, f.err
	}
	return f.rows[0], f.err
}

// CreateGroup handles creation requests issued by the endpoint under test.
func (f *apiGroupFixture) CreateGroup(_ context.Context, actor, name string) (string, error) {
	f.actor, f.name = actor, name
	return "group-id", f.err
}

// RenameGroup captures the identifier and proposed group name.
func (f *apiGroupFixture) RenameGroup(_ context.Context, actor, id, name string) error {
	f.actor, f.id, f.name = actor, id, name
	return f.err
}

// DeleteGroup records which group the caller requested to delete.
func (f *apiGroupFixture) DeleteGroup(_ context.Context, actor, id string) error {
	f.actor, f.id = actor, id
	return f.err
}

func TestGroupAPI(t *testing.T) {
	t.Parallel()

	t.Run("list returns authorized metadata", func(t *testing.T) {
		t.Parallel()

		f := &apiGroupFixture{rows: []group.Group{{
			ID:   "group-id",
			Name: "Operations",
			Slug: "internal-slug",
			Role: group.Viewer,
		}}}
		r := apiResourceRequest(http.MethodGet, "", "", "")
		w := httptest.NewRecorder()
		API{Groups: f}.ListGroups(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `[{"id":"group-id","name":"Operations","role":"viewer"}]`, w.Body.String())
		assert.Equal(t, "alice", f.actor)
	})
	t.Run("empty list is an array", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		API{Groups: &apiGroupFixture{}}.ListGroups(w, apiResourceRequest(http.MethodGet, "", "", ""))
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `[]`, w.Body.String())
	})
	t.Run("get forwards immutable identifier and principal", func(t *testing.T) {
		t.Parallel()

		f := &apiGroupFixture{rows: []group.Group{{
			ID:   "group-id",
			Name: "Operations",
			Role: group.Manager,
		}}}
		w := httptest.NewRecorder()
		API{Groups: f}.GetGroup(w, apiResourceRequest(http.MethodGet, "", "group", "group-id"))
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `{"id":"group-id","name":"Operations","role":"manager"}`, w.Body.String())
		assert.Equal(t, "alice", f.actor)
		assert.Equal(t, "group-id", f.id)
	})
	t.Run("unknown group returns not found", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		API{Groups: &apiGroupFixture{err: group.ErrNotFound}}.GetGroup(w, apiResourceRequest(http.MethodGet, "", "group", "missing"))
		assert.Equal(t, http.StatusNotFound, w.Code)
	})
	t.Run("create returns immutable identifier", func(t *testing.T) {
		t.Parallel()

		f := &apiGroupFixture{}
		w := httptest.NewRecorder()
		API{Groups: f, Logger: slog.Default()}.CreateGroup(w, apiResourceRequest(http.MethodPost, `{"name":"Operations"}`, "", ""))
		require.Equal(t, http.StatusCreated, w.Code)
		assert.JSONEq(t, `{"id":"group-id"}`, w.Body.String())
		assert.Equal(t, "alice", f.actor)
		assert.Equal(t, "Operations", f.name)
	})
	t.Run("invalid create never reaches storage", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		API{}.CreateGroup(w, apiResourceRequest(http.MethodPost, `{"name":"Operations","role":"manager"}`, "", ""))
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
	t.Run("rename forwards actor and target", func(t *testing.T) {
		t.Parallel()

		f := &apiGroupFixture{}
		w := httptest.NewRecorder()
		API{Groups: f, Logger: slog.Default()}.UpdateGroup(w, apiResourceRequest(http.MethodPut, `{"name":"Renamed"}`, "group", "group-id"))
		require.Equal(t, http.StatusNoContent, w.Code)
		assert.Empty(t, w.Body.String())
		assert.Equal(t, "alice", f.actor)
		assert.Equal(t, "group-id", f.id)
		assert.Equal(t, "Renamed", f.name)
	})
	t.Run("delete forwards actor and target", func(t *testing.T) {
		t.Parallel()

		f := &apiGroupFixture{}
		w := httptest.NewRecorder()
		API{Groups: f, Logger: slog.Default()}.DeleteGroup(w, apiResourceRequest(http.MethodDelete, "", "group", "group-id"))
		require.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, "alice", f.actor)
		assert.Equal(t, "group-id", f.id)
	})
	t.Run("repository refusal maps to forbidden", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		API{Groups: &apiGroupFixture{err: group.ErrForbidden}}.DeleteGroup(w, apiResourceRequest(http.MethodDelete, "", "group", "group-id"))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
}

// apiDirectoryFixture exposes only the persisted role and directory rows.
type apiDirectoryFixture struct {
	// Repository supplies the operations outside this fixture.
	accounts.Repository
	// admin controls the administrator lookup result.
	admin bool
	// actor records the account performing the operation.
	actor string
	// rows supplies the records returned by the repository.
	rows []accounts.LocalUser
}

// IsAdministrator supplies the administrator decision used by the caller.
func (f *apiDirectoryFixture) IsAdministrator(_ context.Context, actor string) (bool, error) {
	f.actor = actor
	return f.admin, nil
}

// LocalUsers returns the accounts configured for the directory response.
func (f *apiDirectoryFixture) LocalUsers(context.Context) ([]accounts.LocalUser, error) {
	return f.rows, nil
}
func TestListUsers(t *testing.T) {
	t.Parallel()

	t.Run("returns public account metadata only", func(t *testing.T) {
		t.Parallel()

		f := &apiDirectoryFixture{
			admin: true,
			rows: []accounts.LocalUser{{
				Username:            "alice",
				Enabled:             true,
				Admin:               true,
				Founder:             true,
				HasLocalCredentials: true,
			}},
		}
		w := httptest.NewRecorder()
		API{Accounts: accounts.New(f, true, "")}.ListUsers(w, apiResourceRequest(http.MethodGet, "", "", ""))
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `[{"username":"alice","enabled":true,"admin":true,"founder":true,"has_local_credentials":true,"has_external_identity":false}]`, w.Body.String())
		assert.Equal(t, "alice", f.actor)
	})
	t.Run("ordinary account cannot list users", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		API{Accounts: accounts.New(&apiDirectoryFixture{}, true, "")}.ListUsers(w, apiResourceRequest(http.MethodGet, "", "", ""))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
}
