package benchmark

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPing(t *testing.T) {
	t.Parallel()

	t.Run("rejects failed responses", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "Unavailable", http.StatusServiceUnavailable)
		}))
		defer server.Close()
		if got := ping(context.Background(), server.Client(), server.URL); got != "HTTP 503" {
			t.Fatalf("unexpected result: %s", got)
		}
	})

	t.Run("rejects misleading success bodies", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, "not a ping acknowledgement")
		}))
		defer server.Close()
		if got := ping(context.Background(), server.Client(), server.URL); got != "unexpected acknowledgement" {
			t.Fatalf("unexpected result: %s", got)
		}
	})
}
