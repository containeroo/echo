package endpoint

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/secret"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSecretForms(t *testing.T) {
	t.Parallel()

	t.Run("group member sees references but cannot create external bindings", func(t *testing.T) {
		t.Parallel()

		p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
		require.NoError(t, err)

		var body bytes.Buffer
		data := secretsData{
			Prefix:    "/echo",
			ScopePath: "/groups/group",
			CanWrite:  true,
			Secrets: []secret.Entry{
				{
					Name:   "token",
					Source: secret.Encrypted,
					UsedBy: 1,
					Receivers: []secret.ReceiverReference{{
						ID:   "receiver-id",
						Name: "Ops",
						Slug: "ops",
					}},
				},
				{
					Name:   "external",
					Source: secret.Environment,
				},
			},
		}
		renderErr := p.templates["secrets"].ExecuteTemplate(&body, "content", data)
		require.NoError(t, renderErr)

		root := parseRenderedHTML(t, body.String())

		assert.Contains(t, body.String(), `${token}`)
		assert.Contains(t, body.String(), "<th>Reference</th>")
		requireElement(t, root, "button", map[string]string{"data-copy": `${token}`, "aria-label": "Copy reference for token"})
		requireElement(t, root, "button", map[string]string{"data-open-dialog": "secret-usage-token"})
		usage := requireElement(t, root, "dialog", map[string]string{"id": "secret-usage-token"})
		requireElement(t, usage, "a", map[string]string{"href": "/echo/groups/group/receivers/ops/edit"})
		assert.Nil(t, findElement(root, "dialog", map[string]string{"id": "secret-usage-external"}))

		requireElement(
			t,
			root,
			"input",
			map[string]string{
				"name":  "source",
				"value": "encrypted",
				"type":  "hidden",
			},
		)
		actual := findElement(root, "dialog", map[string]string{"id": "edit-secret-external"})
		assert.Nil(t, actual)

		actual2 := findElement(root, "dialog", map[string]string{"id": "delete-secret-token"})
		assert.Nil(t, actual2)
		assert.Contains(t, body.String(), `Managed by administrator`)

		editor := requireElement(
			t,
			root,
			"dialog",
			map[string]string{"id": "edit-secret-token"},
		)
		requireElement(t, editor, "button", map[string]string{"data-secret-load": ""})
		fields := requireElement(
			t,
			editor,
			"div",
			map[string]string{"data-secret-edit-fields": ""},
		)

		assert.True(t, hasAttribute(fields, "hidden"))
	})

	t.Run("administrator can choose all credential sources", func(t *testing.T) {
		t.Parallel()

		p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
		require.NoError(t, err)

		var body bytes.Buffer
		renderErr := p.templates["secrets"].ExecuteTemplate(
			&body,
			"content",
			secretsData{
				Admin:     true,
				Global:    true,
				CanWrite:  true,
				Prefix:    "/echo",
				ScopePath: "/admin",
				Secrets: []secret.Entry{
					{Name: "environment-binding", Source: secret.Environment},
				},
			},
		)
		require.NoError(t, renderErr)

		root := parseRenderedHTML(t, body.String())

		assert.Contains(t, body.String(), `Global secrets`)

		source := requireElement(t, root, "select", map[string]string{
			"name":                        "source",
			"data-environment-policy-url": "/echo/api/secrets/environment-policy",
		})
		requireElement(t, root, "form", map[string]string{
			"data-secret-edit":            "",
			"data-environment-policy-url": "/echo/api/secrets/environment-policy",
		})
		requireElement(t, source, "option", map[string]string{"value": "env"})
		requireElement(t, source, "option", map[string]string{"value": "file"})
		requireElement(
			t,
			root,
			"input",
			map[string]string{"name": "value", "type": "password"},
		)
	})
}

// revealRepository supplies a credential result without accessing PostgreSQL.
type revealRepository struct {
	// Repository supplies the operations outside this fixture.
	secret.Repository
	// read handles the explicit value request.
	read func(context.Context, string) (string, error)
}

// SecretValue delegates the read to the test callback.
func (r revealRepository) SecretValue(ctx context.Context, name string) (string, error) {
	return r.read(ctx, name)
}

// secretRevealRequest builds an explicit JSON form request.
func secretRevealRequest(t *testing.T) *http.Request {
	t.Helper()

	r := httptest.NewRequest(
		http.MethodPost,
		"/groups/group/secrets",
		strings.NewReader("operation=reveal&name=token"),
	)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Accept", "application/json")
	require.NoError(t, r.ParseForm())
	return r
}

func TestRevealSecret(t *testing.T) {
	t.Parallel()

	t.Run("explicit POST returns value with no-store", func(t *testing.T) {
		t.Parallel()

		repo := revealRepository{
			read: func(_ context.Context, name string) (string, error) {
				assert.Equal(t, "token", name)
				return "private-token", nil
			},
		}
		w := httptest.NewRecorder()
		Secrets(repo, nil)(w, secretRevealRequest(t))

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))

		var result secretValueResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		assert.Equal(t, "private-token", result.Value)
	})

	t.Run("forbidden read does not return a credential", func(t *testing.T) {
		t.Parallel()

		repo := revealRepository{
			read: func(context.Context, string) (string, error) {
				return "private-token", group.ErrForbidden
			},
		}
		w := httptest.NewRecorder()
		Secrets(repo, nil)(w, secretRevealRequest(t))

		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.NotContains(t, w.Body.String(), "private-token")
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	})

	t.Run("storage errors are redacted", func(t *testing.T) {
		t.Parallel()

		repo := revealRepository{
			read: func(context.Context, string) (string, error) {
				return "", errors.New("private-token")
			},
		}
		w := httptest.NewRecorder()
		Secrets(repo, nil)(w, secretRevealRequest(t))

		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.NotContains(t, w.Body.String(), "private-token")
	})

	t.Run("requires explicit JSON request", func(t *testing.T) {
		t.Parallel()

		r := secretRevealRequest(t)
		r.Header.Del("Accept")
		w := httptest.NewRecorder()
		Secrets(revealRepository{}, nil)(w, r)

		assert.Equal(t, http.StatusNotAcceptable, w.Code)
	})
}

// catalogRepository records scoped mutations and returns metadata for picker requests.
type catalogRepository struct {
	// Repository supplies the operations outside this fixture.
	secret.Repository
	// entries contains only the visible scope's secret metadata.
	entries []secret.Entry
	// created receives the exact credential submitted to the repository.
	created secret.Input
	// err controls creation failure.
	err error
}

// Secrets returns the metadata visible in the current scope.
func (r *catalogRepository) Secrets(context.Context) ([]secret.Entry, error) {
	return r.entries, nil
}

// CreateSecret records a creation attempt without exposing credentials in the response.
func (r *catalogRepository) CreateSecret(_ context.Context, input secret.Input) error {
	r.created = input
	return r.err
}

func TestSecretPickerCatalog(t *testing.T) {
	t.Parallel()

	repo := &catalogRepository{entries: []secret.Entry{{
		Name:      "token",
		Source:    secret.Encrypted,
		UsedBy:    1,
		Receivers: []secret.ReceiverReference{{ID: "private-receiver-id", Name: "Private receiver"}},
	}}}
	r := httptest.NewRequest(http.MethodGet, "/groups/hq/secrets", nil)
	r.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	Secrets(repo, nil)(w, r)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	assert.JSONEq(t, `[{"name":"token","source":"encrypted","used_by":1}]`, w.Body.String())
	assert.NotContains(t, w.Body.String(), "private-receiver-id")
}

func TestInlineSecretCreation(t *testing.T) {
	t.Parallel()

	t.Run("success returns no credential or redirect", func(t *testing.T) {
		t.Parallel()

		repo := &catalogRepository{}
		r := httptest.NewRequest(http.MethodPost, "/groups/hq/secrets", strings.NewReader("operation=create-inline&name=token&source=encrypted&value=private-value"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "application/json")
		w := httptest.NewRecorder()
		Secrets(repo, nil)(w, r)

		require.Equal(t, http.StatusNoContent, w.Code)
		assert.Empty(t, w.Body.String())
		assert.Empty(t, w.Header().Get("Location"))
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
		assert.Equal(t, secret.Input{
			Name:   "token",
			Source: secret.Encrypted,
			Value:  "private-value",
		}, repo.created)
	})

	t.Run("duplicate retains safe validation error", func(t *testing.T) {
		t.Parallel()

		repo := &catalogRepository{err: secret.ErrExists}
		r := httptest.NewRequest(http.MethodPost, "/groups/hq/secrets", strings.NewReader("operation=create-inline&name=token&source=encrypted&value=private-value"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "application/json")
		w := httptest.NewRecorder()
		Secrets(repo, &Pages{})(w, r)

		require.Equal(t, http.StatusConflict, w.Code)
		assert.Contains(t, w.Body.String(), "A secret with this name already exists.")
		assert.NotContains(t, w.Body.String(), "private-value")
	})
}

func TestEncodedSecretFormLimit(t *testing.T) {
	t.Parallel()

	t.Run("accepts a maximally percent-encoded valid value", func(t *testing.T) {
		t.Parallel()
		value := strings.Repeat("%", secret.MaxValueSize)
		input := secret.Input{
			Name:   "token",
			Source: secret.Encrypted,
			Value:  value,
		}
		require.NoError(t, secret.Validate(input))
		repo := &catalogRepository{}
		form := url.Values{"operation": {"create-inline"}, "name": {input.Name}, "source": {string(input.Source)}, "value": {input.Value}}
		r := httptest.NewRequest(http.MethodPost, "/groups/hq/secrets", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "application/json")
		w := httptest.NewRecorder()
		Secrets(repo, &Pages{})(w, r)
		require.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, input, repo.created)
	})

	t.Run("bounds encoded input before mutation", func(t *testing.T) {
		t.Parallel()
		repo := &catalogRepository{}
		form := url.Values{"operation": {"create-inline"}, "name": {"token"}, "source": {"encrypted"}, "value": {strings.Repeat("%", maxSecretFormBodySize)}}
		r := httptest.NewRequest(http.MethodPost, "/groups/hq/secrets", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "application/json")
		w := httptest.NewRecorder()
		Secrets(repo, &Pages{})(w, r)
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Empty(t, repo.created)
	})
}
