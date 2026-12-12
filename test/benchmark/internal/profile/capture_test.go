package profile

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/profiling"
	"github.com/containeroo/echo/test/benchmark/internal/config"
)

func TestSaveCapture(t *testing.T) {
	t.Parallel()
	t.Run("unique private artifact names", func(t *testing.T) {
		t.Parallel()
		output := filepath.Join(t.TempDir(), "report.json")
		data := compressedFixture(t)
		first, size, err := save(context.Background(), output, profiling.CPU, bytes.NewReader(data))
		if err != nil || size != int64(len(data)) {
			t.Fatalf("save: %s %d %v", first, size, err)
		}
		second, _, err := save(context.Background(), output, profiling.CPU, bytes.NewReader(data))
		if err != nil || first == second || !strings.HasSuffix(second, ".pprof") {
			t.Fatalf("expected unique profile: %s %v", second, err)
		}
		info, err := os.Stat(filepath.Join(filepath.Dir(output), first))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("unexpected permissions: %v", info.Mode())
		}
	})
	t.Run("invalid capture leaves no artifact", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		output := filepath.Join(dir, "report.json")
		data := compressedFixture(t)
		for _, body := range [][]byte{nil, []byte("profiling error"), data[:len(data)-4]} {
			if _, _, err := save(context.Background(), output, profiling.CPU, bytes.NewReader(body)); err == nil {
				t.Fatal("invalid capture accepted")
			}
		}
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != 0 {
			t.Fatalf("unexpected artifacts: %v %v", files, err)
		}
	})
	t.Run("trace uses its own extension", func(t *testing.T) {
		t.Parallel()
		output := filepath.Join(t.TempDir(), "report.json")
		name, _, err := save(context.Background(), output, profiling.Trace, strings.NewReader("go 1.23 trace\x00\x00\x00sample"))
		if err != nil || !strings.HasSuffix(name, ".trace") {
			t.Fatalf("unexpected trace: %s %v", name, err)
		}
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
		settings := config.Profiling{Mode: "cpu", URL: server.URL, Token: token, Duration: time.Second}
		result := <-Start(context.Background(), settings, output)
		if result.Err != nil || result.Profile == nil {
			t.Fatalf("capture: %+v", result)
		}
		if result.Profile.Mode != "cpu" || result.Profile.Replica != 1 || result.Profile.Bytes != int64(len(data)) || result.Profile.ReceivedAt.Before(result.Profile.RequestedAt) {
			t.Fatalf("unexpected metadata: %+v", result.Profile)
		}
	})
	t.Run("does not follow redirects", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		}))
		defer server.Close()
		output := filepath.Join(t.TempDir(), "report.json")
		settings := config.Profiling{Mode: "cpu", URL: server.URL, Token: strings.Repeat("a", 64), Duration: time.Second}
		result := <-Start(context.Background(), settings, output)
		if result.Err == nil || !strings.Contains(result.Err.Error(), "HTTP 302") {
			t.Fatalf("expected redirect error: %+v", result)
		}
	})
	t.Run("cancellation before capture", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		result := <-Start(ctx, config.Profiling{Mode: "cpu", Duration: time.Second}, filepath.Join(t.TempDir(), "report.json"))
		if !errors.Is(result.Err, context.Canceled) || result.Profile != nil {
			t.Fatalf("expected canceled capture: %+v", result)
		}
	})
}

func compressedFixture(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write([]byte("sample profile")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
