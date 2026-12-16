package runner

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/pprof"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunBenchmarkWithProfile(t *testing.T) {
	t.Run("records heap capture without credentials", func(t *testing.T) {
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
		profiler := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/profile" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer "+token {
				http.Error(w, "invalid profile request", http.StatusBadRequest)
				return
			}

			pprof.Handler("heap").ServeHTTP(w, r)
		}))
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
		require.NoError(t, Run(t.Context(), config, io.Discard))

		report, err := benchreport.Read(config.OutputFile)
		require.NoError(t, err)
		require.NotNil(t, report.Profile)
		assert.Equal(t, "heap", report.Profile.Mode)
		assert.Equal(t, 1, report.Profile.Replica)
		assert.Positive(t, report.Profile.Bytes)
		assert.Equal(t, report.Successful, report.Committed)

		info, err := os.Stat(filepath.Join(filepath.Dir(config.OutputFile), report.Profile.File))
		require.NoError(t, err)
		assert.Equal(t, report.Profile.Bytes, info.Size())

		data, err := os.ReadFile(config.OutputFile)
		require.NoError(t, err)
		assert.False(t, strings.Contains(string(data), token), "token leaked into report")
	})
}
