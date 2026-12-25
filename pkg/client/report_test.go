package client

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/pkg/protocol"
)

func TestReport(t *testing.T) {
	t.Parallel()

	t.Run("start and completion retain correlation and prefix", func(t *testing.T) {
		t.Parallel()

		id := protocol.NewRunID()
		token := strings.Repeat("a", 32)
		// request records the reporting route, correlation and diagnostic text.
		type request struct {
			// path is the reporting endpoint.
			path string
			// rid is the execution correlation identifier.
			rid string
			// body contains the plain-text diagnostic.
			body string
		}
		requests := make(chan request, 6)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			assert.Equal(t, http.MethodPost, r.Method)
			assert.Equal(t, "Bearer "+token, r.Header.Get("Authorization"))
			requests <- request{path: r.URL.Path, rid: r.URL.Query().Get("rid"), body: string(body)}
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		api, err := New(server.URL+"/echo/ping/backup", token, WithRequestTimeout(time.Second))
		require.NoError(t, err)

		require.NoError(t, api.Start(t.Context(), id))
		require.NoError(t, api.Heartbeat(t.Context(), id))
		require.NoError(t, api.Progress(t.Context(), id, "Uploading archive"))
		require.NoError(t, api.Complete(t.Context(), id, 0, "Backup complete"))
		require.NoError(t, api.Complete(t.Context(), id, 7, "disk full"))
		require.NoError(t, api.Ping(t.Context()))

		assert.Equal(t, request{path: "/echo/ping/backup/start", rid: id}, <-requests)
		assert.Equal(t, request{path: "/echo/ping/backup/heartbeat", rid: id}, <-requests)
		assert.Equal(t, request{path: "/echo/ping/backup/progress", rid: id, body: "Uploading archive"}, <-requests)
		assert.Equal(t, request{path: "/echo/ping/backup/0", rid: id, body: "Backup complete"}, <-requests)
		assert.Equal(t, request{path: "/echo/ping/backup/7", rid: id, body: "disk full"}, <-requests)
		assert.Equal(t, request{path: "/echo/ping/backup"}, <-requests)
	})

	t.Run("invalid reports never reach the network", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		api, err := New(server.URL+"/ping/backup", "", WithRequestTimeout(time.Second))
		require.NoError(t, err)

		require.Error(t, api.Start(t.Context(), "invalid"))
		require.Error(t, api.Complete(t.Context(), "", 256, ""))
		require.Error(t, api.Complete(t.Context(), "", 0, "requires correlation"))
		require.Error(t, api.Heartbeat(t.Context(), ""))
		require.Error(t, api.Progress(t.Context(), "invalid", "ready"))
		id := protocol.NewRunID()
		require.Error(t, api.Progress(t.Context(), id, strings.Repeat("x", protocol.MaxMessageBytes+1)))
		require.Error(t, api.Complete(t.Context(), id, 0, "\xff"))
		require.Error(t, api.Fail(t.Context(), "", strings.Repeat("x", protocol.MaxMessageBytes+1)))
		assert.Zero(t, calls.Load())
	})
}

func TestConcurrentReports(t *testing.T) {
	t.Parallel()

	first := protocol.NewRunID()
	second := protocol.NewRunID()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/echo/ping/backup/heartbeat":
			assert.Equal(t, first, r.URL.Query().Get("rid"))
		case "/echo/ping/backup/progress":
			assert.Equal(t, second, r.URL.Query().Get("rid"))
		case "/echo/ping/backup":
			assert.Empty(t, r.URL.RawQuery)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	api, err := New(server.URL+"/echo/ping/backup", "")
	require.NoError(t, err)

	var workers sync.WaitGroup
	for range 8 {
		workers.Go(func() { assert.NoError(t, api.Heartbeat(t.Context(), first)) })
		workers.Go(func() { assert.NoError(t, api.Progress(t.Context(), second, "working")) })
		workers.Go(func() { assert.NoError(t, api.Ping(t.Context())) })
	}
	workers.Wait()

	assert.Equal(t, "/echo/ping/backup", api.url.Path)
	assert.Empty(t, api.url.RawQuery)
}

func TestReportMetrics(t *testing.T) {
	t.Parallel()
	id := protocol.NewRunID()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		assert.Equal(t, id, r.URL.Query().Get("rid"))
		assert.Equal(t, "/ping/backup/report/0", r.URL.Path)
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.JSONEq(t, `{"metrics":{"files":12},"message":"done"}`, string(body))
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	api, err := New(server.URL+"/ping/backup", "")
	require.NoError(t, err)
	require.NoError(t, api.ReportMetrics(t.Context(), "0", id, protocol.Metrics{"files": 12}, "done"))
	require.ErrorIs(t, api.ReportMetrics(t.Context(), "start", id, protocol.Metrics{"files": 12}, ""), protocol.ErrInvalidMetrics)
}
