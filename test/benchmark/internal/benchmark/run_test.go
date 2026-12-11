package benchmark

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRun(t *testing.T) {
	t.Parallel()

	t.Run("committed reports match acknowledgements", func(t *testing.T) {
		t.Parallel()
		var committed atomic.Int64
		mux := http.NewServeMux()
		mux.HandleFunc("/ping/", func(w http.ResponseWriter, _ *http.Request) {
			committed.Add(1)
			_, _ = fmt.Fprint(w, "OK\n")
		})
		mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, "%s %d\n", reportMetric, committed.Load())
		})
		server := httptest.NewServer(mux)
		defer server.Close()

		config := fixtureOptions(t, server.URL)
		config.OutputFile = filepath.Join(t.TempDir(), "result.json")
		if err := Run(context.Background(), config, io.Discard); err != nil {
			t.Fatal(err)
		}
		report, err := ReadReport(config.OutputFile)
		if err != nil {
			t.Fatal(err)
		}
		if report.Successful != report.Committed || report.Workload.Signals != 1 {
			t.Fatalf("invalid report: %+v", report)
		}
	})

	t.Run("missing commits fail the benchmark", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		mux.HandleFunc("/ping/", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, "OK\n")
		})
		mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, "%s 0\n", reportMetric)
		})
		server := httptest.NewServer(mux)
		defer server.Close()

		err := Run(context.Background(), fixtureOptions(t, server.URL), io.Discard)
		if err == nil || !strings.Contains(err.Error(), "differs from HTTP acknowledgements") {
			t.Fatalf("expected commit mismatch, got %v", err)
		}
	})
}

// fixtureOptions creates a small seeded ID file and short benchmark phases.
func fixtureOptions(t *testing.T, base string) Config {
	t.Helper()
	ids := filepath.Join(t.TempDir(), "ids")
	if err := os.WriteFile(ids, []byte("550e8400-e29b-41d4-a716-446655440000\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return Config{
		URL:         base,
		MetricsURL:  base + "/metrics",
		IDsFile:     ids,
		Concurrency: 4,
		Duration:    100 * time.Millisecond,
		Warmup:      50 * time.Millisecond,
	}
}
