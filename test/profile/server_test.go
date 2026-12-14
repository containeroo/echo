package profile

import (
	"compress/gzip"
	"github.com/containeroo/echo/test/profile/protocol"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrivateHandler(t *testing.T) {
	t.Parallel()
	token := strings.Repeat("a", 64)
	server := Handler(protocol.Heap, token)
	t.Run("requires bearer token", func(t *testing.T) {
		t.Parallel()
		response := httptest.NewRecorder()
		server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/profile", nil))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("unexpected status: %d", response.Code)
		}
	})
	t.Run("does not expose default pprof mux", func(t *testing.T) {
		t.Parallel()
		request := httptest.NewRequest(http.MethodGet, "/debug/pprof/heap", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		if response.Code != http.StatusNotFound {
			t.Fatalf("unexpected status: %d", response.Code)
		}
	})
	t.Run("rejects forced garbage collection", func(t *testing.T) {
		t.Parallel()
		request := httptest.NewRequest(http.MethodGet, "/profile?gc=1", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("unexpected status: %d", response.Code)
		}
	})
	t.Run("rejects non-GET requests", func(t *testing.T) {
		t.Parallel()
		request := httptest.NewRequest(http.MethodPost, "/profile", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		if response.Code != http.StatusMethodNotAllowed {
			t.Fatalf("unexpected status: %d", response.Code)
		}
	})
	t.Run("exports a binary heap profile", func(t *testing.T) {
		t.Parallel()
		request := httptest.NewRequest(http.MethodGet, "/profile", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("unexpected status: %d", response.Code)
		}
		reader, err := gzip.NewReader(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = reader.Close() }()
		data, err := io.ReadAll(reader)
		if err != nil || len(data) == 0 {
			t.Fatalf("invalid heap profile: %v", err)
		}
	})
}

func TestTimedParameters(t *testing.T) {
	t.Parallel()
	if !validQuery(protocol.CPU, httptest.NewRequest(http.MethodGet, "/profile?seconds=30", nil)) {
		t.Fatal("valid duration rejected")
	}
	for _, query := range []string{"", "?seconds=0", "?seconds=61", "?seconds=1.5", "?seconds=1&seconds=2", "?seconds=1&debug=1", "?seconds=1&bad;query"} {
		if validQuery(protocol.CPU, httptest.NewRequest(http.MethodGet, "/profile"+query, nil)) {
			t.Fatalf("invalid query accepted: %s", query)
		}
	}
	if validQuery(protocol.Trace, httptest.NewRequest(http.MethodGet, "/profile?seconds=11", nil)) {
		t.Fatal("oversized trace accepted")
	}
}
