package system

import (
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	t.Parallel()

	t.Run("extracts identity and selected scalar metrics", func(t *testing.T) {
		t.Parallel()

		result := parse("127.0.0.1:8081", strings.NewReader(`
# TYPE echo_build_info gauge
echo_build_info{version="v1.2.3"} 1
# TYPE echo_instance_info gauge
echo_instance_info{hostname="echo\"01",roles="server,ingestion"} 1
# TYPE process_resident_memory_bytes gauge
process_resident_memory_bytes 4.0583168e+07
# TYPE go_goroutines gauge
go_goroutines 42
# TYPE echo_signal_reports_total counter
echo_signal_reports_total{kind="ping"} 123
echo_signal_reports_total{kind="fail"} 0
# TYPE echo_signals gauge
echo_signals 100000
`))

		assert.Empty(t, result.Error)
		assert.Equal(t, "127.0.0.1:8081", result.Address)
		assert.Equal(t, `echo"01`, result.Hostname)
		assert.Equal(t, []string{"server", "ingestion"}, result.Roles)
		assert.Equal(t, "v1.2.3", result.Version)
		assert.ElementsMatch(t, []Sample{
			{Name: "process_resident_memory_bytes", Value: 40583168},
			{Name: "go_goroutines", Value: 42},
			{Name: "echo_signal_reports_total", Labels: map[string]string{"kind": "ping"}, Value: 123},
			{Name: "echo_signal_reports_total", Labels: map[string]string{"kind": "fail"}, Value: 0},
		}, result.Samples)
	})

	t.Run("rejects malformed exposition", func(t *testing.T) {
		t.Parallel()

		result := parse("remote", strings.NewReader("echo_build_info not-a-number\n"))

		assert.Equal(t, "invalid metrics response", result.Error)
		assert.Empty(t, result.Samples)
	})

	t.Run("rejects unrelated endpoints", func(t *testing.T) {
		t.Parallel()

		result := parse("remote", strings.NewReader("go_goroutines 42\n"))

		assert.Equal(t, "not an Echo metrics endpoint", result.Error)
		assert.Empty(t, result.Samples)
	})

	t.Run("allows absent optional identity and skips unsupported metrics", func(t *testing.T) {
		t.Parallel()

		result := parse("remote", strings.NewReader(`# TYPE echo_build_info gauge
echo_build_info{version="test"} 1
# TYPE go_goroutines untyped
go_goroutines 42
`))

		assert.Empty(t, result.Error)
		assert.Equal(t, "test", result.Version)
		assert.Empty(t, result.Hostname)
		assert.Empty(t, result.Roles)
		assert.Empty(t, result.Samples)
	})
}

func TestScrapeLocal(t *testing.T) {
	t.Parallel()

	t.Run("gathers without HTTP", func(t *testing.T) {
		t.Parallel()

		registry := prometheus.NewRegistry()
		build := prometheus.NewGauge(prometheus.GaugeOpts{
			Name:        "echo_build_info",
			Help:        "Build information.",
			ConstLabels: prometheus.Labels{"version": "test"},
		})
		build.Set(1)

		goroutines := prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "go_goroutines",
			Help: "Number of goroutines.",
		})
		goroutines.Set(42)

		registry.MustRegister(build, goroutines)

		service, err := New(nil, registry, nil)
		require.NoError(t, err)

		result := service.scrapeLocal(t.Context())

		assert.Empty(t, result.Error)
		assert.Equal(t, "local", result.Address)
		assert.Equal(t, "test", result.Version)
		assert.Equal(t, []Sample{{Name: "go_goroutines", Value: 42}}, result.Samples)
	})

	t.Run("reports unavailable metrics", func(t *testing.T) {
		t.Parallel()

		service, err := New(nil, nil, nil)
		require.NoError(t, err)

		assert.Equal(t, Instance{Address: "local", Error: "metrics unavailable"}, service.scrapeLocal(t.Context()))
	})
}
