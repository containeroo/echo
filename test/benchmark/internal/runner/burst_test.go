package runner

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/report"
)

func TestVerifyBurstCoverage(t *testing.T) {
	t.Parallel()
	out := report.NewWriter(io.Discard)
	require.NoError(t, verifyBurstCoverage("3 0 0", 3, 3, out))
	assert.Error(t, verifyBurstCoverage("1 1 0", 3, 3, out))
	assert.Error(t, verifyBurstCoverage("3 0 1", 3, 3, out))
	assert.Error(t, verifyBurstCoverage("3 0 0", 3, 2, out))
	assert.Error(t, verifyBurstCoverage("3 0", 3, 3, out))
}

func TestIngestionReady(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /second/readyz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	server := httptest.NewServer(mux)
	defer server.Close()
	replicas := []config.Replica{{MetricsURL: server.URL + "/metrics"}, {MetricsURL: server.URL + "/second/metrics"}}
	assert.True(t, ingestionReady(t.Context(), server.Client(), replicas[:1]))
	assert.False(t, ingestionReady(t.Context(), server.Client(), replicas))
}
