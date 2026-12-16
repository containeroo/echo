package runner

import (
	"bytes"
	"context"
	"errors"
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

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

func TestRunBenchmark(t *testing.T) {
	t.Parallel()

	t.Run("non-ingestion diagnostics are included without counting them as acknowledgements", func(t *testing.T) {
		t.Parallel()
		var committed atomic.Int64
		mux := http.NewServeMux()
		mux.HandleFunc("/ping/", func(w http.ResponseWriter, _ *http.Request) {
			committed.Add(1)
			_, _ = fmt.Fprint(w, "OK\n")
		})
		mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, "%s %d\n", metrics.ReportCounter, committed.Load())
		})
		server := httptest.NewServer(mux)
		defer server.Close()
		var scrapes atomic.Int64
		observer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, "%s 0\necho_scheduler_processed_signals_total %d\n", metrics.ReportCounter, scrapes.Add(1)-1)
		}))
		defer observer.Close()
		config := fixtureOptions(t, server.URL)
		config.Workload.Warmup = 0
		config.Observers = []benchconfig.Observer{{MetricsURL: observer.URL}}
		config.Topology = "split"
		config.Outage.SchedulerBatchSize = 512
		config.ProcessCount = 2
		config.OutputFile = filepath.Join(t.TempDir(), "result.json")

		if err := Run(t.Context(), config, io.Discard); err != nil {
			t.Fatal(err)
		}

		report, err := benchreport.Read(config.OutputFile)
		if err != nil {
			t.Fatal(err)
		}

		if report.Counters["echo_scheduler_processed_signals_total"] != 1 || report.Committed != committed.Load() || report.Topology != "split" || report.ProcessCount != 2 || report.SchedulerBatchSize != 512 {
			t.Fatalf("unexpected observer report: %+v", report)
		}
	})

	t.Run("committed reports match acknowledgements", func(t *testing.T) {
		t.Parallel()
		var committed atomic.Int64
		mux := http.NewServeMux()
		mux.HandleFunc("/ping/", func(w http.ResponseWriter, _ *http.Request) {
			committed.Add(1)
			_, _ = fmt.Fprint(w, "OK\n")
		})
		mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, "%s %d\n", metrics.ReportCounter, committed.Load())
		})
		server := httptest.NewServer(mux)
		defer server.Close()

		config := fixtureOptions(t, server.URL)
		config.OutputFile = filepath.Join(t.TempDir(), "result.json")
		config.Summary = true
		var output bytes.Buffer

		if err := Run(context.Background(), config, &output); err != nil {
			t.Fatal(err)
		}

		if !strings.Contains(output.String(), "Verified benchmark results") || strings.Contains(output.String(), "Measured-window diagnostics") {
			t.Fatalf("unexpected compact output: %s", output.String())
		}

		report, err := benchreport.Read(config.OutputFile)
		if err != nil {
			t.Fatal(err)
		}

		if report.Successful != report.Committed || report.Workload.Signals != 1 {
			t.Fatalf("invalid report: %+v", report)
		}
	})

	t.Run("output failure preserves verified JSON result", func(t *testing.T) {
		t.Parallel()
		var committed atomic.Int64
		mux := http.NewServeMux()
		mux.HandleFunc("/ping/", func(w http.ResponseWriter, _ *http.Request) {
			committed.Add(1)
			_, _ = fmt.Fprintln(w, "OK")
		})
		mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, "%s %d\n", metrics.ReportCounter, committed.Load())
		})
		server := httptest.NewServer(mux)
		defer server.Close()

		config := fixtureOptions(t, server.URL)
		config.OutputFile = filepath.Join(t.TempDir(), "result.json")
		failure := errors.New("output unavailable")
		output := failingOutput{err: failure}

		if err := Run(t.Context(), config, output); !errors.Is(err, failure) {
			t.Fatalf("expected output failure, got %v", err)
		}

		if _, err := benchreport.Read(config.OutputFile); err != nil {
			t.Fatalf("verified report was not saved: %v", err)
		}
	})

	t.Run("two replicas share measured traffic and exclude warmup", func(t *testing.T) {
		t.Parallel()
		var config benchconfig.Config
		for i := range 2 {
			var committed atomic.Int64
			mux := http.NewServeMux()
			mux.HandleFunc("/ping/", func(w http.ResponseWriter, _ *http.Request) {
				committed.Add(1)
				_, _ = fmt.Fprintln(w, "OK")
			})
			mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, "%s %d\n", metrics.ReportCounter, committed.Load())
			})
			server := httptest.NewServer(mux)
			t.Cleanup(server.Close)
			if i == 0 {
				config = fixtureOptions(t, server.URL)
				continue
			}
			config.Replicas = append(config.Replicas, benchconfig.Replica{
				URL: server.URL, MetricsURL: server.URL + "/metrics",
			})
		}
		config.OutputFile = filepath.Join(t.TempDir(), "result.json")

		if err := Run(t.Context(), config, io.Discard); err != nil {
			t.Fatal(err)
		}

		report, err := benchreport.Read(config.OutputFile)
		if err != nil {
			t.Fatal(err)
		}

		counts := report.ReplicaAcknowledgements
		if len(counts) != 2 || counts[0] <= 0 || counts[1] <= 0 || counts[0]+counts[1] != report.Committed || counts[0]-counts[1] > int64(config.Workload.Concurrency) || counts[1]-counts[0] > int64(config.Workload.Concurrency) {
			t.Fatalf("unexpected replica counts %v for %d commits", counts, report.Committed)
		}
	})

	t.Run("missing commits fail the benchmark", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		mux.HandleFunc("/ping/", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, "OK\n")
		})
		mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, "%s 0\n", metrics.ReportCounter)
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
func fixtureOptions(t *testing.T, base string) benchconfig.Config {
	t.Helper()
	ids := filepath.Join(t.TempDir(), "ids")

	if err := os.WriteFile(ids, []byte("550e8400-e29b-41d4-a716-446655440000\n"), 0600); err != nil {
		t.Fatal(err)
	}

	return benchconfig.Config{
		Replicas: []benchconfig.Replica{
			{
				URL:        base,
				MetricsURL: base + "/metrics",
			},
		},
		Workload: benchconfig.Workload{
			IDsFile:     ids,
			Concurrency: 4,
			Duration:    100 * time.Millisecond,
			Warmup:      50 * time.Millisecond,
		},
	}
}

// failingOutput simulates a failed console destination.
type failingOutput struct {
	err error // Error returned by every write.
}

// Write rejects all output.
func (w failingOutput) Write([]byte) (int, error) {
	return 0, w.err
}
