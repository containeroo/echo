package postgres

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/auth"
	frontendendpoint "github.com/containeroo/echo/internal/http/endpoint/frontend"
	"github.com/containeroo/echo/internal/http/server"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/role"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// groupAPIHandler runs the production REST routes with real storage and bearer authentication.
func groupAPIHandler(s *Store) http.Handler {
	return server.New(server.Config{
		Roles:     role.Set{role.Server},
		Logger:    slog.Default(),
		PublicURL: "http://echo.example.com",
		Identity:  &auth.Service{},
		Pages:     &frontendendpoint.Pages{},
		Static:    fstest.MapFS{},
		Groups:    s,
		Signals:   signal.New(s, notification.Validate, nil, s.icons),
		Secrets:   s,
		Tokens:    s,
	}).Application
}

// groupAPIToken creates a real opaque credential through the existing token repository.
func groupAPIToken(t *testing.T, s *Store, actor string, input apitoken.Input) string {
	t.Helper()
	_, token, err := s.CreateToken(t.Context(), actor, input)
	require.NoError(t, err)
	return token
}

// groupAPIRequest executes a REST request and verifies that it was not redirected.
func groupAPIRequest(t *testing.T, handler http.Handler, token, method, path, body string, status int) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body)).WithContext(t.Context())
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	require.Equal(t, status, w.Code, "%s %s: %s", method, path, w.Body.String())
	assert.Empty(t, w.Header().Get("Location"))
	return w
}

// createdAPIID extracts the immutable identifier returned by a creation request.
func createdAPIID(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	var result struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.NotEmpty(t, result.ID)
	return result.ID
}

func TestAPIGroupIdentifiers(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	handler := groupAPIHandler(s)
	id := createGroup(t, s, "HQ")
	token := groupAPIToken(t, s, "admin", apitoken.Input{Kind: apitoken.Instance, Name: "Operations"})
	const slugPath = "/groups/hq"
	uuidPath := "/groups/" + id
	const receiverBody = `{"name":"Webhook","kind":"webhook","settings":{"url":"https://example.com/webhook","method":"POST"}}`
	const secretBody = `{"name":"api-key","source":"encrypted","value":"value"}`

	t.Run("group responses expose slug and immutable UUID", func(t *testing.T) {
		bySlug := groupAPIRequest(t, handler, token, http.MethodGet, slugPath, "", http.StatusOK)
		byID := groupAPIRequest(t, handler, token, http.MethodGet, uuidPath, "", http.StatusOK)
		assert.JSONEq(t, byID.Body.String(), bySlug.Body.String())
		assert.JSONEq(t, `{"id":"`+id+`","slug":"hq","name":"HQ","role":"manager"}`, bySlug.Body.String())
		for _, path := range []string{"/groups", "/admin/groups"} {
			list := groupAPIRequest(t, handler, token, http.MethodGet, path, "", http.StatusOK)
			assert.Contains(t, list.Body.String(), `"slug":"hq"`)
			assert.Contains(t, list.Body.String(), `"id":"`+id+`"`)
		}
	})

	t.Run("all scoped resource routes accept either group identifier", func(t *testing.T) {
		// Alternate the two forms across mutations so both resolve to the same persisted resources.
		for _, base := range []string{slugPath, uuidPath} {
			other := uuidPath
			if base == uuidPath {
				other = slugPath
			}
			receiver := createdAPIID(t, groupAPIRequest(t, handler, token, http.MethodPost, base+"/receivers", receiverBody, http.StatusCreated))
			groupAPIRequest(t, handler, token, http.MethodPost, base+"/secrets", secretBody, http.StatusCreated)
			signalBody := `{"title":"Backup","every":"24h","receiver_ids":["` + receiver + `"]}`
			signalID := createdAPIID(t, groupAPIRequest(t, handler, token, http.MethodPost, base+"/signals", signalBody, http.StatusCreated))
			groupAPIRequest(t, handler, token, http.MethodPut, other+"/signals/"+signalID, signalBody, http.StatusOK)
			groupAPIRequest(t, handler, token, http.MethodPut, other+"/signals/"+signalID+"/receivers/"+receiver, `{"enabled":false}`, http.StatusNoContent)
			groupAPIRequest(t, handler, token, http.MethodPut, other+"/receivers/"+receiver, receiverBody, http.StatusOK)
			groupAPIRequest(t, handler, token, http.MethodPut, other+"/secrets/api-key", `{"value":"rotated"}`, http.StatusNoContent)

			for _, suffix := range []string{"/signals", "/signals/" + signalID, "/history", "/signals/" + signalID + "/history", "/receivers", "/receivers/" + receiver, "/secrets", "/secrets/api-key"} {
				bySlug := groupAPIRequest(t, handler, token, http.MethodGet, slugPath+suffix, "", http.StatusOK)
				byID := groupAPIRequest(t, handler, token, http.MethodGet, uuidPath+suffix, "", http.StatusOK)
				assert.JSONEq(t, byID.Body.String(), bySlug.Body.String(), suffix)
			}
			stored := groupAPIRequest(t, handler, token, http.MethodGet, other+"/signals/"+signalID, "", http.StatusOK)
			assert.Contains(t, stored.Body.String(), `"group_id":"`+id+`"`)
			groupAPIRequest(t, handler, token, http.MethodDelete, other+"/signals/"+signalID, "", http.StatusNoContent)
			groupAPIRequest(t, handler, token, http.MethodDelete, other+"/receivers/"+receiver, "", http.StatusNoContent)
			groupAPIRequest(t, handler, token, http.MethodDelete, other+"/secrets/api-key", "", http.StatusNoContent)
		}
	})

	t.Run("administrative mutations resolve either form and retain the slug on rename", func(t *testing.T) {
		groupAPIRequest(t, handler, token, http.MethodPut, "/admin/groups/hq", `{"name":"Renamed"}`, http.StatusNoContent)
		groupAPIRequest(t, handler, token, http.MethodPut, "/admin/groups/"+id, `{"name":"HQ again"}`, http.StatusNoContent)
		bySlug := groupAPIRequest(t, handler, token, http.MethodGet, slugPath, "", http.StatusOK)
		assert.JSONEq(t, `{"id":"`+id+`","slug":"hq","name":"HQ again","role":"manager"}`, bySlug.Body.String())
		other := createGroup(t, s, "Disposable")
		groupAPIRequest(t, handler, token, http.MethodDelete, "/admin/groups/"+other, "", http.StatusNoContent)
		groupAPIRequest(t, handler, token, http.MethodDelete, "/admin/groups/hq", "", http.StatusNoContent)
		groupAPIRequest(t, handler, token, http.MethodGet, uuidPath, "", http.StatusForbidden)
		groupAPIRequest(t, handler, token, http.MethodGet, slugPath, "", http.StatusForbidden)
	})

	t.Run("unknown group errors are unchanged", func(t *testing.T) {
		for _, identifier := range []string{"missing", "550e8400-e29b-41d4-a716-446655440000"} {
			groupAPIRequest(t, handler, token, http.MethodGet, "/groups/"+identifier, "", http.StatusForbidden)
			groupAPIRequest(t, handler, token, http.MethodPost, "/groups/"+identifier+"/signals", `{"title":"Backup","every":"24h"}`, http.StatusForbidden)
			groupAPIRequest(t, handler, token, http.MethodPut, "/admin/groups/"+identifier, `{"name":"Renamed"}`, http.StatusForbidden)
			groupAPIRequest(t, handler, token, http.MethodDelete, "/admin/groups/"+identifier, "", http.StatusBadRequest)
		}
	})
}

// groupPermissionSignalBody is a valid signal creation request used for permission checks.
const groupPermissionSignalBody = `{"title":"Backup","every":"24h"}`

func TestAPIGroupIdentifierPermissions(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	handler := groupAPIHandler(s)
	id := createGroup(t, s, "HQ")
	other := createGroup(t, s, "Other")
	otherScope := scoped(t, "admin", other)
	foreignSignal := createSignal(t, s, otherScope, signal.SaveRequest{Title: "Foreign", ExpectedEvery: time.Hour})
	foreignReceiver := createReceiver(t, s, otherScope, signal.Receiver{
		Name: "Foreign", Kind: signal.ReceiverWebhook,
		Settings: signal.ReceiverSettings{URL: "https://example.com/webhook", Method: http.MethodPost},
	})
	require.NoError(t, s.CreateSecret(otherScope, secret.Input{Name: "foreign", Source: secret.Encrypted, Value: "private"}))
	require.NoError(t, s.CreateLocalUser(t.Context(), "alice", "hash"))
	require.NoError(t, s.SetMembership(t.Context(), "admin", id, "alice", group.Member))
	require.NoError(t, s.SetMembership(t.Context(), "admin", other, "alice", group.Member))

	t.Run("group token only accesses its own group and cannot mutate foreign resources", func(t *testing.T) {
		token := groupAPIToken(t, s, "admin", apitoken.Input{Kind: apitoken.Group, Name: "Group", GroupID: id})
		assertGroupTokenScope(t, handler, token, "hq", foreignSignal.ID, foreignReceiver.ID)
		assertGroupTokenScope(t, handler, token, id, foreignSignal.ID, foreignReceiver.ID)
		for _, identifier := range []string{"other", other, "missing"} {
			groupAPIRequest(t, handler, token, http.MethodGet, "/groups/"+identifier+"/signals", "", http.StatusForbidden)
			groupAPIRequest(t, handler, token, http.MethodPost, "/groups/"+identifier+"/signals", groupPermissionSignalBody, http.StatusForbidden)
		}
		_, err := s.Signal(otherScope, foreignSignal.ID)
		require.NoError(t, err)
		_, err = s.ReceiverMetadata(otherScope, foreignReceiver.ID)
		require.NoError(t, err)
	})

	t.Run("personal token honors selected scope and live membership", func(t *testing.T) {
		token := groupAPIToken(t, s, "alice", apitoken.Input{Kind: apitoken.Personal, Name: "Personal", GroupIDs: []string{id}})
		for _, identifier := range []string{"hq", id} {
			base := "/groups/" + identifier
			groupAPIRequest(t, handler, token, http.MethodGet, base+"/signals", "", http.StatusOK)
			groupAPIRequest(t, handler, token, http.MethodPost, base+"/signals", groupPermissionSignalBody, http.StatusCreated)
		}
		for _, identifier := range []string{"other", other} {
			groupAPIRequest(t, handler, token, http.MethodGet, "/groups/"+identifier, "", http.StatusForbidden)
		}
		require.NoError(t, s.SetMembership(t.Context(), "admin", id, "alice", group.Viewer))
		for _, identifier := range []string{"hq", id} {
			base := "/groups/" + identifier
			groupAPIRequest(t, handler, token, http.MethodGet, base+"/signals", "", http.StatusOK)
			groupAPIRequest(t, handler, token, http.MethodPost, base+"/signals", groupPermissionSignalBody, http.StatusForbidden)
			groupAPIRequest(t, handler, token, http.MethodGet, base+"/secrets", "", http.StatusForbidden)
		}
		require.NoError(t, s.SetMembership(t.Context(), "admin", id, "alice", ""))
		groupAPIRequest(t, handler, token, http.MethodGet, "/groups/hq", "", http.StatusForbidden)
		groupAPIRequest(t, handler, token, http.MethodGet, "/groups/"+id, "", http.StatusForbidden)
	})

	t.Run("read-only group and instance tokens can read but cannot write", func(t *testing.T) {
		groupToken := groupAPIToken(t, s, "admin", apitoken.Input{Kind: apitoken.Group, Name: "Read group", GroupID: id, ReadOnly: true})
		instanceToken := groupAPIToken(t, s, "admin", apitoken.Input{Kind: apitoken.Instance, Name: "Read instance", ReadOnly: true})
		assertReadOnlyGroupToken(t, handler, groupToken, id)
		assertReadOnlyGroupToken(t, handler, instanceToken, id)
		groupAPIRequest(t, handler, instanceToken, http.MethodGet, "/groups/other/signals", "", http.StatusOK)
		groupAPIRequest(t, handler, groupToken, http.MethodGet, "/groups/other/signals", "", http.StatusForbidden)
	})

	t.Run("personal administrator token cannot use administrative group routes", func(t *testing.T) {
		token := groupAPIToken(t, s, "admin", apitoken.Input{Kind: apitoken.Personal, Name: "Admin personal", AllGroups: true})
		for _, identifier := range []string{"hq", id} {
			groupAPIRequest(t, handler, token, http.MethodGet, "/groups/"+identifier, "", http.StatusOK)
			groupAPIRequest(t, handler, token, http.MethodPut, "/admin/groups/"+identifier, `{"name":"Denied"}`, http.StatusForbidden)
			groupAPIRequest(t, handler, token, http.MethodDelete, "/admin/groups/"+identifier, "", http.StatusForbidden)
		}
	})
}

// assertGroupTokenScope verifies that a group token can write locally but cannot access foreign resources.
func assertGroupTokenScope(t *testing.T, handler http.Handler, token, identifier, signalID, receiverID string) {
	t.Helper()

	base := "/groups/" + identifier
	groupAPIRequest(t, handler, token, http.MethodGet, base+"/signals", "", http.StatusOK)
	groupAPIRequest(t, handler, token, http.MethodPost, base+"/signals", groupPermissionSignalBody, http.StatusCreated)

	groupAPIRequest(t, handler, token, http.MethodGet, base+"/signals/"+signalID, "", http.StatusNotFound)
	groupAPIRequest(t, handler, token, http.MethodDelete, base+"/signals/"+signalID, "", http.StatusNotFound)
	groupAPIRequest(t, handler, token, http.MethodGet, base+"/receivers/"+receiverID, "", http.StatusNotFound)
	groupAPIRequest(t, handler, token, http.MethodDelete, base+"/receivers/"+receiverID, "", http.StatusNotFound)
	groupAPIRequest(t, handler, token, http.MethodGet, base+"/secrets/foreign", "", http.StatusNotFound)
	groupAPIRequest(t, handler, token, http.MethodPut, base+"/secrets/foreign", `{"value":"denied"}`, http.StatusNotFound)
	groupAPIRequest(t, handler, token, http.MethodDelete, base+"/secrets/foreign", "", http.StatusNotFound)
	groupAPIRequest(t, handler, token, http.MethodGet, base+"/signals/"+signalID+"/history", "", http.StatusNotFound)

	groupAPIRequest(t, handler, token, http.MethodPut, "/admin/groups/"+identifier, `{"name":"Denied"}`, http.StatusForbidden)
}

// assertReadOnlyGroupToken checks that reads work and writes are forbidden through both group identifiers.
func assertReadOnlyGroupToken(t *testing.T, handler http.Handler, token, id string) {
	t.Helper()

	for _, identifier := range []string{"hq", id} {
		base := "/groups/" + identifier
		groupAPIRequest(t, handler, token, http.MethodGet, base+"/signals", "", http.StatusOK)
		groupAPIRequest(t, handler, token, http.MethodPost, base+"/signals", groupPermissionSignalBody, http.StatusForbidden)
		groupAPIRequest(t, handler, token, http.MethodDelete, "/admin/groups/"+identifier, "", http.StatusForbidden)
	}
}
