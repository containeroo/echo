package profile

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/internal/profile/protocol"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveCapture(t *testing.T) {
	t.Parallel()
	t.Run("unique private artifact names", func(t *testing.T) {
		t.Parallel()
		output := filepath.Join(t.TempDir(), "report.json")
		data := compressedFixture(t)

		first, size, err := save(context.Background(), output, protocol.ModeCPU, bytes.NewReader(data))
		require.NoError(t, err)
		assert.Equal(t, int64(len(data)), size)

		second, _, err := save(context.Background(), output, protocol.ModeCPU, bytes.NewReader(data))
		require.NoError(t, err)
		assert.NotEqual(t, first, second)
		assert.Equal(t, ".pprof", filepath.Ext(second))

		info, err := os.Stat(filepath.Join(filepath.Dir(output), first))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0600), info.Mode().Perm())
	})
	rejectCapture := func(t *testing.T, body []byte) {
		t.Helper()
		dir := t.TempDir()

		_, _, err := save(t.Context(), filepath.Join(dir, "report.json"), protocol.ModeCPU, bytes.NewReader(body))
		require.Error(t, err)

		files, err := os.ReadDir(dir)
		require.NoError(t, err)
		assert.Empty(t, files)
	}

	t.Run("empty capture", func(t *testing.T) {
		t.Parallel()
		rejectCapture(t, nil)
	})

	t.Run("plain text error", func(t *testing.T) {
		t.Parallel()
		rejectCapture(t, []byte("profiling error"))
	})

	t.Run("truncated gzip", func(t *testing.T) {
		t.Parallel()
		data := compressedFixture(t)
		rejectCapture(t, data[:len(data)-4])
	})

	t.Run("trace uses its own extension", func(t *testing.T) {
		t.Parallel()
		output := filepath.Join(t.TempDir(), "report.json")

		name, _, err := save(context.Background(), output, protocol.ModeTrace, strings.NewReader("go 1.23 trace\x00\x00\x00sample"))
		require.NoError(t, err)
		assert.Equal(t, ".trace", filepath.Ext(name))
	})
}

func TestCapture(t *testing.T) {
	t.Parallel()
	t.Run("exports authenticated binary response", func(t *testing.T) {
		t.Parallel()
		token := strings.Repeat("a", 64)
		data := compressedFixture(t)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+token || r.URL.Path != "/profile" || r.URL.RawQuery != "seconds=1" {
				http.Error(w, "unexpected request", http.StatusBadRequest)
				return
			}
			_, _ = w.Write(data)
		}))
		defer server.Close()
		output := filepath.Join(t.TempDir(), "report.json")
		settings := config.Profiling{
			Mode:     "cpu",
			URL:      server.URL,
			Token:    token,
			Duration: time.Second,
		}
		result := <-Start(context.Background(), settings, output)
		require.NoError(t, result.Err)
		require.NotNil(t, result.Profile)
		assert.Equal(t, "cpu", result.Profile.Mode)
		assert.Equal(t, 1, result.Profile.Replica)
		assert.Equal(t, int64(len(data)), result.Profile.Bytes)
		assert.False(t, result.Profile.ReceivedAt.Before(result.Profile.RequestedAt))
	})

	t.Run("does not follow redirects", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		}))
		defer server.Close()
		output := filepath.Join(t.TempDir(), "report.json")
		settings := config.Profiling{
			Mode:     "cpu",
			URL:      server.URL,
			Token:    strings.Repeat("a", 64),
			Duration: time.Second,
		}
		result := <-Start(context.Background(), settings, output)
		require.ErrorContains(t, result.Err, "HTTP 302")
	})

	t.Run("cancellation before capture", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		result := <-Start(ctx, config.Profiling{Mode: "cpu", Duration: time.Second}, filepath.Join(t.TempDir(), "report.json"))
		require.ErrorIs(t, result.Err, context.Canceled)
		assert.Nil(t, result.Profile)
	})
}

// compressedFixture builds a valid gzip payload for capture tests.
func compressedFixture(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)

	_, err := writer.Write([]byte("sample profile"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	return buffer.Bytes()
}
