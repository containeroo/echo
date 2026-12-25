package api

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/containeroo/echo/internal/group"
	response "github.com/containeroo/echo/internal/http/response"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
)

func TestAPIInput(t *testing.T) {
	t.Parallel()

	t.Run("unknown JSON field rejected", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest("POST", "/api/v1/groups", strings.NewReader(`{"name":"hq","admin":true}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		var i groupInput

		assert.False(t, response.DecodeJSON(w, r, &i, response.MaxJSONBodySize))
		assert.Equal(t, 400, w.Code)
	})

	t.Run("trailing document rejected", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest("POST", "/api/v1/groups", strings.NewReader(`{"name":"hq"}{}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		var i groupInput

		assert.False(t, response.DecodeJSON(w, r, &i, response.MaxJSONBodySize))
		assert.Equal(t, 400, w.Code)
	})

	t.Run("null is not an object", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest("POST", "/api/v1/groups", strings.NewReader(`null`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		i := groupInput{Name: "unchanged"}
		assert.False(t, response.DecodeJSON(w, r, &i, response.MaxJSONBodySize))
		assert.Equal(t, 400, w.Code)
		assert.Equal(t, "unchanged", i.Name)
	})

	t.Run("trailing document does not modify the destination", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest("POST", "/api/v1/groups", strings.NewReader(`{"name":"new"}{}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		i := groupInput{Name: "unchanged"}
		assert.False(t, response.DecodeJSON(w, r, &i, response.MaxJSONBodySize))
		assert.Equal(t, "unchanged", i.Name)
	})

	t.Run("valid object populates the destination", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest("POST", "/api/v1/groups", strings.NewReader(`{"name":"hq"}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		var i groupInput
		assert.True(t, response.DecodeJSON(w, r, &i, response.MaxJSONBodySize))
		assert.Equal(t, "hq", i.Name)
	})
}

func TestAPIDecodeLimit(t *testing.T) {
	t.Parallel()

	const body = `{"name":"hq"}`
	t.Run("exact limit accepted", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
		w := httptest.NewRecorder()
		var input groupInput
		assert.True(t, response.DecodeJSON(w, r, &input, int64(len(body))))
		assert.Equal(t, "hq", input.Name)
	})

	t.Run("one extra byte rejected without modifying destination", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body+" "))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		input := groupInput{Name: "unchanged"}
		assert.False(t, response.DecodeJSON(w, r, &input, int64(len(body))))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Equal(t, "unchanged", input.Name)
	})

	t.Run("unsupported media type rejected", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "text/plain")
		w := httptest.NewRecorder()
		var input groupInput
		assert.False(t, response.DecodeJSON(w, r, &input, response.MaxJSONBodySize))
		assert.Equal(t, http.StatusUnsupportedMediaType, w.Code)
	})
}

func TestAPIError(t *testing.T) {
	t.Parallel()

	t.Run("nil error does not write", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		assert.False(t, (API{}).apiError(w, httptest.NewRequest(http.MethodGet, "/", nil), nil))
		assert.Empty(t, w.Body.String())
	})

	t.Run("wrapped forbidden error", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		assert.True(t, (API{}).apiError(w, httptest.NewRequest(http.MethodGet, "/", nil), fmt.Errorf("private: %w", group.ErrForbidden)))
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.NotContains(t, w.Body.String(), "private")
	})

	t.Run("missing resource", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		assert.True(t, (API{}).apiError(w, httptest.NewRequest(http.MethodGet, "/", nil), signal.ErrUnknown))
		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("secret conflict", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		assert.True(t, (API{}).apiError(w, httptest.NewRequest(http.MethodGet, "/", nil), secret.ErrInUse))
		assert.Equal(t, http.StatusConflict, w.Code)
	})

	t.Run("invalid resource", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		assert.True(t, (API{}).apiError(w, httptest.NewRequest(http.MethodGet, "/", nil), signal.InvalidField("title", "private value")))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.NotContains(t, w.Body.String(), "private value")
	})

	t.Run("unexpected failure redacts response and logs", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		api := API{Logger: slog.New(slog.NewTextHandler(&logs, nil))}
		w := httptest.NewRecorder()
		assert.True(t, api.apiError(w, httptest.NewRequest(http.MethodGet, "/", nil), errors.New("private-token")))
		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.NotContains(t, w.Body.String(), "private-token")
		assert.NotContains(t, logs.String(), "private-token")
		assert.Contains(t, logs.String(), "backend_failure")
	})
}
