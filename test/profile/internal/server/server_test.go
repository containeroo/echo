package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/containeroo/echo/test/internal/profile/protocol"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPrivateHandler(t *testing.T) {
	t.Parallel()
	token := strings.Repeat("a", 64)
	server := Handler(protocol.ModeHeap, token)
	t.Run("requires bearer token", func(t *testing.T) {
		t.Parallel()
		response := httptest.NewRecorder()
		server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/profile", nil))
		assert.Equal(t, http.StatusUnauthorized, response.Code)
	})

	t.Run("does not expose default pprof mux", func(t *testing.T) {
		t.Parallel()
		request := httptest.NewRequest(http.MethodGet, "/debug/pprof/heap", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		assert.Equal(t, http.StatusNotFound, response.Code)
	})

	t.Run("rejects forced garbage collection", func(t *testing.T) {
		t.Parallel()
		request := httptest.NewRequest(http.MethodGet, "/profile?gc=1", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		assert.Equal(t, http.StatusBadRequest, response.Code)
	})

	t.Run("rejects non-GET requests", func(t *testing.T) {
		t.Parallel()
		request := httptest.NewRequest(http.MethodPost, "/profile", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		assert.Equal(t, http.StatusMethodNotAllowed, response.Code)
	})

	t.Run("exports a binary heap profile", func(t *testing.T) {
		t.Parallel()
		request := httptest.NewRequest(http.MethodGet, "/profile", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		require.Equal(t, http.StatusOK, response.Code)

		reader, err := gzip.NewReader(response.Body)
		require.NoError(t, err)
		defer reader.Close() // nolint:errcheck

		data, err := io.ReadAll(reader)
		require.NoError(t, err)
		assert.NotEmpty(t, data)
	})
}

func TestTimedParameters(t *testing.T) {
	t.Parallel()

	validateCPU := queryValidator(protocol.ModeCPU)
	validateTrace := queryValidator(protocol.ModeTrace)

	t.Run("valid CPU duration", func(t *testing.T) {
		t.Parallel()
		assert.True(t, validateCPU("seconds=30"))
	})

	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		assert.False(t, validateCPU(""))
	})

	t.Run("zero", func(t *testing.T) {
		t.Parallel()
		assert.False(t, validateCPU("seconds=0"))
	})

	t.Run("too long", func(t *testing.T) {
		t.Parallel()
		assert.False(t, validateCPU("seconds=61"))
	})

	t.Run("fractional", func(t *testing.T) {
		t.Parallel()
		assert.False(t, validateCPU("seconds=1.5"))
	})

	t.Run("duplicate", func(t *testing.T) {
		t.Parallel()
		assert.False(t, validateCPU("seconds=1&seconds=2"))
	})

	t.Run("extra parameter", func(t *testing.T) {
		t.Parallel()
		assert.False(t, validateCPU("seconds=1&debug=1"))
	})

	t.Run("invalid encoding", func(t *testing.T) {
		t.Parallel()
		assert.False(t, validateCPU("seconds=1&bad;query"))
	})

	t.Run("trace above limit", func(t *testing.T) {
		t.Parallel()
		assert.False(t, validateTrace("seconds=11"))
	})
}
