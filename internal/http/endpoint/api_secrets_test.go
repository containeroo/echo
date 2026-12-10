package endpoint

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/secret"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// apiSecretFixture captures scoped metadata and mutations without exposing secret reads.
type apiSecretFixture struct {
	apiSecrets
	rows  []secret.Entry
	input secret.Input
	scope group.Scope
	name  string
	value string
	err   error
}

func (f *apiSecretFixture) Secrets(ctx context.Context) ([]secret.Entry, error) {
	f.scope = group.FromContext(ctx)
	return f.rows, f.err
}

func (f *apiSecretFixture) SecretMetadata(ctx context.Context, name string) (secret.Entry, error) {
	f.scope = group.FromContext(ctx)
	f.name = name
	if len(f.rows) == 0 {
		return secret.Entry{}, f.err
	}
	return f.rows[0], f.err
}

func (f *apiSecretFixture) CreateSecret(ctx context.Context, input secret.Input) error {
	f.scope = group.FromContext(ctx)
	f.input = input
	return f.err
}

func (f *apiSecretFixture) RotateSecret(ctx context.Context, name, value string) error {
	f.scope = group.FromContext(ctx)
	f.name, f.value = name, value
	return f.err
}

func (f *apiSecretFixture) DeleteSecret(ctx context.Context, name string) error {
	f.scope = group.FromContext(ctx)
	f.name = name
	return f.err
}
func TestSecretAPI(t *testing.T) {
	t.Parallel()

	t.Run("list omits receiver metadata and preserves scope", func(t *testing.T) {
		t.Parallel()

		f := &apiSecretFixture{rows: []secret.Entry{{
			Name:      "hook",
			Source:    secret.Encrypted,
			UsedBy:    1,
			Receivers: []secret.ReceiverReference{{ID: "private-receiver"}},
		}}}
		w := httptest.NewRecorder()
		API{Secrets: f}.ListSecrets(w, apiResourceRequest(http.MethodGet, "", "", ""))
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `[{"name":"hook","source":"encrypted","used_by":1}]`, w.Body.String())
		assert.Equal(t, "group-id", f.scope.GroupID)
	})
	t.Run("get returns metadata only", func(t *testing.T) {
		t.Parallel()

		f := &apiSecretFixture{rows: []secret.Entry{{Name: "hook", Source: secret.Environment}}}
		w := httptest.NewRecorder()
		API{Secrets: f}.GetSecret(w, apiResourceRequest(http.MethodGet, "", "name", "hook"))
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `{"name":"hook","source":"env","used_by":0}`, w.Body.String())
		assert.Equal(t, "hook", f.name)
	})
	t.Run("unavailable secret returns not found", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		API{Secrets: &apiSecretFixture{err: secret.ErrUnavailable}}.GetSecret(w, apiResourceRequest(http.MethodGet, "", "name", "missing"))
		assert.Equal(t, http.StatusNotFound, w.Code)
	})
	t.Run("create does not return credential", func(t *testing.T) {
		t.Parallel()

		f := &apiSecretFixture{}
		w := httptest.NewRecorder()
		API{Secrets: f, Logger: slog.Default()}.CreateSecret(w, apiResourceRequest(http.MethodPost, `{"name":"hook","source":"encrypted","value":"private-credential"}`, "", ""))
		require.Equal(t, http.StatusCreated, w.Code)
		assert.JSONEq(t, `{"name":"hook"}`, w.Body.String())
		assert.Equal(t, secret.Input{
			Name:   "hook",
			Source: secret.Encrypted,
			Value:  "private-credential",
		}, f.input)
		assert.Equal(t, "group-id", f.scope.GroupID)
	})
	t.Run("duplicate create returns conflict", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		API{Secrets: &apiSecretFixture{err: secret.ErrExists}}.CreateSecret(w, apiResourceRequest(http.MethodPost, `{"name":"hook","source":"encrypted","value":"private-credential"}`, "", ""))
		assert.Equal(t, http.StatusConflict, w.Code)
		assert.NotContains(t, w.Body.String(), "private-credential")
	})
	t.Run("rotation uses path name and returns no value", func(t *testing.T) {
		t.Parallel()

		f := &apiSecretFixture{}
		w := httptest.NewRecorder()
		API{Secrets: f, Logger: slog.Default()}.UpdateSecret(w, apiResourceRequest(http.MethodPut, `{"value":"replacement"}`, "name", "hook"))
		require.Equal(t, http.StatusNoContent, w.Code)
		assert.Empty(t, w.Body.String())
		assert.Equal(t, "hook", f.name)
		assert.Equal(t, "replacement", f.value)
	})
	t.Run("rotation cannot change source", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		API{}.UpdateSecret(w, apiResourceRequest(http.MethodPut, `{"value":"replacement","source":"file"}`, "name", "hook"))
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
	t.Run("delete returns no content", func(t *testing.T) {
		t.Parallel()

		f := &apiSecretFixture{}
		w := httptest.NewRecorder()
		API{Secrets: f, Logger: slog.Default()}.DeleteSecret(w, apiResourceRequest(http.MethodDelete, "", "name", "hook"))
		require.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, "hook", f.name)
	})
	t.Run("referenced secret cannot be deleted", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		API{Secrets: &apiSecretFixture{err: secret.ErrInUse}}.DeleteSecret(w, apiResourceRequest(http.MethodDelete, "", "name", "hook"))
		assert.Equal(t, http.StatusConflict, w.Code)
	})
}
