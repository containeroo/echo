package client

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAllowedTransport(t *testing.T) {
	t.Parallel()

	t.Run("accepts remote HTTPS", func(t *testing.T) {
		t.Parallel()

		assert.True(t, allowedTransport(&url.URL{
			Scheme: "https",
			Host:   "echo.example.com",
		}))
	})

	t.Run("accepts loopback hostname HTTP", func(t *testing.T) {
		t.Parallel()

		assert.True(t, allowedTransport(&url.URL{
			Scheme: "http",
			Host:   "localhost:8081",
		}))
	})

	t.Run("accepts IPv4 loopback HTTP", func(t *testing.T) {
		t.Parallel()

		assert.True(t, allowedTransport(&url.URL{
			Scheme: "http",
			Host:   "127.0.0.1:8081",
		}))
	})

	t.Run("accepts IPv6 loopback HTTP", func(t *testing.T) {
		t.Parallel()

		assert.True(t, allowedTransport(&url.URL{
			Scheme: "http",
			Host:   "[::1]:8081",
		}))
	})

	t.Run("rejects remote HTTP", func(t *testing.T) {
		t.Parallel()

		assert.False(t, allowedTransport(&url.URL{
			Scheme: "http",
			Host:   "echo:8081",
		}))
	})

	t.Run("rejects nonloopback IPv4 HTTP", func(t *testing.T) {
		t.Parallel()

		assert.False(t, allowedTransport(&url.URL{
			Scheme: "http",
			Host:   "192.0.2.1:8081",
		}))
	})

	t.Run("rejects nonloopback IPv6 HTTP", func(t *testing.T) {
		t.Parallel()

		assert.False(t, allowedTransport(&url.URL{
			Scheme: "http",
			Host:   "[2001:db8::1]:8081",
		}))
	})

	t.Run("rejects unsupported schemes", func(t *testing.T) {
		t.Parallel()

		assert.False(t, allowedTransport(&url.URL{
			Scheme: "ftp",
			Host:   "localhost",
		}))
	})

	t.Run("rejects nil URL", func(t *testing.T) {
		t.Parallel()

		assert.False(t, allowedTransport(nil))
	})
}

func TestIsLoopback(t *testing.T) {
	t.Parallel()

	t.Run("localhost is allowed", func(t *testing.T) {
		t.Parallel()

		assert.True(t, isLoopback("localhost"))
	})

	t.Run("IPv4 loopback is allowed", func(t *testing.T) {
		t.Parallel()

		assert.True(t, isLoopback("127.0.0.1"))
	})

	t.Run("IPv6 loopback is allowed", func(t *testing.T) {
		t.Parallel()

		assert.True(t, isLoopback("::1"))
	})

	t.Run("other loopback addresses are rejected", func(t *testing.T) {
		t.Parallel()

		assert.False(t, isLoopback("127.0.0.2"))
	})

	t.Run("empty host is rejected", func(t *testing.T) {
		t.Parallel()

		assert.False(t, isLoopback(""))
	})

	t.Run("remote host is rejected", func(t *testing.T) {
		t.Parallel()

		assert.False(t, isLoopback("example.org"))
	})
}
