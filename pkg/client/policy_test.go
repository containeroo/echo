package client

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateURL(t *testing.T) {
	t.Parallel()

	t.Run("accepts a prefixed ping endpoint", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, ValidateURL("https://echo.example.com/tools/echo/ping/backup/"))
	})

	t.Run("accepts loopback without opt-in", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, ValidateURL("http://localhost:8080/ping/backup"))
		require.NoError(t, ValidateURL("http://127.0.0.1:8080/ping/backup"))
		require.NoError(t, ValidateURL("http://[::1]:8080/ping/backup"))
	})

	t.Run("remote HTTP requires explicit opt-in", func(t *testing.T) {
		t.Parallel()
		url := "http://echo.echo.svc:8080/ping/backup"
		require.ErrorContains(t, ValidateURL(url), "requires HTTPS")
		require.NoError(t, ValidateURL(url, WithAllowInsecureHTTP()))
		_, err := New(url, "", WithAllowInsecureHTTP())
		require.NoError(t, err)
	})

	t.Run("insecure HTTP opt-in does not allow other schemes", func(t *testing.T) {
		t.Parallel()
		require.Error(t, ValidateURL("ftp://echo.example.com/ping/backup", WithAllowInsecureHTTP()))
	})

	t.Run("rejects ambiguous path segments", func(t *testing.T) {
		t.Parallel()
		require.Error(t, ValidateURL("https://echo.example.com/echo//ping/backup"))
		require.Error(t, ValidateURL("https://echo.example.com/echo/../ping/backup"))
		require.Error(t, ValidateURL("https://echo.example.com/echo/./ping/backup"))
		require.Error(t, ValidateURL("https://echo.example.com/ping/backup//"))
		require.Error(t, ValidateURL("https://echo.example.com/ping/%62ackup"))
		require.Error(t, ValidateURL("https://echo.example.com/ping/backup%20name"))
	})

	t.Run("rejects missing identifiers and action URLs", func(t *testing.T) {
		t.Parallel()
		require.Error(t, ValidateURL("https://echo.example.com/ping/"))
		require.Error(t, ValidateURL("https://echo.example.com/ping/backup/heartbeat"))
	})

	t.Run("rejects malformed URLs without revealing credentials", func(t *testing.T) {
		t.Parallel()
		err := ValidateURL("https://user:private%zz@echo.example.com/ping/backup")
		require.Error(t, err)
		require.NotContains(t, err.Error(), "private")
	})

	t.Run("rejects query and fragment", func(t *testing.T) {
		t.Parallel()
		require.Error(t, ValidateURL("https://echo.example.com/ping/backup?"))
		require.Error(t, ValidateURL("https://echo.example.com/ping/backup#private"))
		require.Error(t, ValidateURL("https://echo.example.com/ping/backup#"))
	})
}
