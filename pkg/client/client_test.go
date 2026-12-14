package client

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew(t *testing.T) {
	t.Parallel()

	t.Run("accepts route prefix and trailing slash", func(t *testing.T) {
		t.Parallel()

		api, err := New("https://example.com/echo/ping/backup/", strings.Repeat("a", 32), WithRequestTimeout(time.Second))

		require.NoError(t, err)
		assert.Equal(t, "/echo/ping/backup", api.url.Path)
	})

	t.Run("rejects URL credentials without echoing them", func(t *testing.T) {
		t.Parallel()

		_, err := New("https://user:secret@example.com/ping/backup", "", WithRequestTimeout(time.Second))

		require.Error(t, err)
		assert.NotContains(t, err.Error(), "user:secret")
	})

	t.Run("rejects action URL", func(t *testing.T) {
		t.Parallel()

		_, err := New("https://example.com/ping/backup/start", "", WithRequestTimeout(time.Second))
		require.Error(t, err)
	})

	t.Run("rejects query credentials", func(t *testing.T) {
		t.Parallel()

		_, err := New("https://example.com/ping/backup?token=private", "", WithRequestTimeout(time.Second))

		require.Error(t, err)
		assert.NotContains(t, err.Error(), "private")
	})

	t.Run("rejects encoded slash", func(t *testing.T) {
		t.Parallel()

		_, err := New("https://example.com/ping/a%2Fb", "", WithRequestTimeout(time.Second))
		require.Error(t, err)
	})

	t.Run("rejects invalid credential", func(t *testing.T) {
		t.Parallel()

		_, err := New("https://example.com/ping/backup", "short-secret", WithRequestTimeout(time.Second))

		require.Error(t, err)
		assert.NotContains(t, err.Error(), "short-secret")
	})

	t.Run("rejects zero request timeout", func(t *testing.T) {
		t.Parallel()

		_, err := New("https://example.com/ping/backup", "", WithRequestTimeout(0))
		require.Error(t, err)
	})
}

func TestClientOptions(t *testing.T) {
	t.Parallel()

	t.Run("default timeout and optional token", func(t *testing.T) {
		t.Parallel()

		api, err := New("https://echo.example.com/ping/backup", "")
		require.NoError(t, err)
		assert.Empty(t, api.token)
		assert.Equal(t, 5*time.Second, api.options.requestTimeout)
	})

	t.Run("last timeout wins and nil options are ignored", func(t *testing.T) {
		t.Parallel()

		api, err := New("https://echo.example.com/ping/backup", "", WithRequestTimeout(time.Second), nil, WithRequestTimeout(2*time.Second))
		require.NoError(t, err)
		assert.Equal(t, 2*time.Second, api.options.requestTimeout)
	})

	t.Run("negative timeout is rejected", func(t *testing.T) {
		t.Parallel()

		_, err := New("https://echo.example.com/ping/backup", "", WithRequestTimeout(-time.Second))
		require.ErrorContains(t, err, "request timeout must be positive")
	})
}

func TestWithUserAgent(t *testing.T) {
	t.Parallel()

	t.Run("last option wins", func(t *testing.T) {
		t.Parallel()
		api, err := New("https://echo.example.com/ping/job", "", WithUserAgent("echoctl/1.0.0"), WithUserAgent("echoctl/2.0.0"))
		require.NoError(t, err)
		assert.Equal(t, "echoctl/2.0.0", api.options.userAgent)
	})

	t.Run("rejects blank and unsafe values", func(t *testing.T) {
		t.Parallel()
		_, err := New("https://echo.example.com/ping/job", "", WithUserAgent(""))
		require.Error(t, err)
		_, err = New("https://echo.example.com/ping/job", "", WithUserAgent("echoctl/dev\r\nX-Injected: yes"))
		require.Error(t, err)
	})
}
