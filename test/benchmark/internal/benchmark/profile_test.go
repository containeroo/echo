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

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
	"github.com/containeroo/echo/test/profile"
	"github.com/containeroo/echo/test/profile/protocol"
)

func TestRunBenchmarkWithProfile(t *testing.T) {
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
	token := strings.Repeat("a", 64)
	profiler := httptest.NewServer(profile.Handler(protocol.Heap, token))
	defer profiler.Close()

	config := fixtureOptions(t, server.URL)
	config.Workload.Duration = 5 * time.Second
	config.Profiling = benchconfig.Profiling{
		Mode:     "heap",
		URL:      profiler.URL,
		Duration: time.Second,
		Token:    token,
	}
	config.OutputFile = filepath.Join(t.TempDir(), "profile.json")
	if err := Run(context.Background(), config, io.Discard); err != nil {
		t.Fatal(err)
	}
	report, err := benchreport.Read(config.OutputFile)
	if err != nil {
		t.Fatal(err)
	}
	if report.Profile == nil || report.Profile.Mode != "heap" || report.Profile.Replica != 1 || report.Profile.Bytes <= 0 || report.Successful != report.Committed {
		t.Fatal("missing verified capture or acknowledgement mismatch")
	}
	info, err := os.Stat(filepath.Join(filepath.Dir(config.OutputFile), report.Profile.File))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != report.Profile.Bytes {
		t.Fatal("capture size does not match report")
	}
	data, err := os.ReadFile(config.OutputFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), token) {
		t.Fatal("profiling token leaked into report")
	}
}
