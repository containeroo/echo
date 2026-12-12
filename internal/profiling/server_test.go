package profiling

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMode(t *testing.T) {
	t.Parallel()
	t.Run("supported modes", func(t *testing.T) {
		t.Parallel()
		for _, mode := range []Mode{CPU, Allocs, Heap, Mutex, Block, Trace} {
			if !mode.Valid() || !mode.ValidDuration(time.Second) {
				t.Fatalf("unexpected invalid mode: %s", mode)
			}
		}
	})
	t.Run("duration bounds", func(t *testing.T) {
		t.Parallel()
		if CPU.ValidDuration(0) || CPU.ValidDuration(1500*time.Millisecond) || CPU.ValidDuration(MaxDuration+time.Second) || Trace.ValidDuration(MaxTraceDuration+time.Second) {
			t.Fatal("invalid profiling duration accepted")
		}
		if !CPU.ValidDuration(MaxDuration) || !Trace.ValidDuration(MaxTraceDuration) || Mode("unknown").Valid() {
			t.Fatal("invalid profiling bounds")
		}
	})
}

func TestPrivateHandler(t *testing.T) {
	t.Parallel()
	token := strings.Repeat("a", 64)
	server := handler(Heap, token)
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
	if !validQuery(CPU, httptest.NewRequest(http.MethodGet, "/profile?seconds=30", nil)) {
		t.Fatal("valid duration rejected")
	}
	for _, query := range []string{"", "?seconds=0", "?seconds=61", "?seconds=1.5", "?seconds=1&seconds=2", "?seconds=1&debug=1", "?seconds=1&bad;query"} {
		if validQuery(CPU, httptest.NewRequest(http.MethodGet, "/profile"+query, nil)) {
			t.Fatalf("invalid query accepted: %s", query)
		}
	}
	if validQuery(Trace, httptest.NewRequest(http.MethodGet, "/profile?seconds=11", nil)) {
		t.Fatal("oversized trace accepted")
	}
}
