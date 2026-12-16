package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAuthenticate(t *testing.T) {
	t.Parallel()

	t.Run("verified user", func(t *testing.T) {
		t.Parallel()

		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.SetBasicAuth("proxy-member", testPassword)
		response := httptest.NewRecorder()

		assert.True(t, authenticate(response, request))
		assert.Equal(t, "proxy-member", request.Header.Get("X-E2E-Verified-User"))
		assert.Equal(t, "echo-users", request.Header.Get("X-E2E-Verified-Groups"))
		assert.Empty(t, request.Header.Get("Authorization"))
	})

	t.Run("invalid password", func(t *testing.T) {
		t.Parallel()

		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.SetBasicAuth("proxy-member", "wrong-password")
		response := httptest.NewRecorder()

		assert.False(t, authenticate(response, request))
		assert.Equal(t, http.StatusUnauthorized, response.Code)
		assert.Empty(t, request.Header.Get("X-E2E-Verified-User"))
	})

	t.Run("non-basic authorization is preserved", func(t *testing.T) {
		t.Parallel()

		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Header.Set("Authorization", "Bearer test-token")

		assert.True(t, authenticate(httptest.NewRecorder(), request))
		assert.Equal(t, "Bearer test-token", request.Header.Get("Authorization"))
	})
}
