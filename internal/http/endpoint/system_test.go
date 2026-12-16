package endpoint

import (
	"bytes"
	"log/slog"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/internal/system"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSystemPage(t *testing.T) {
	t.Parallel()

	pages, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)

	t.Run("no snapshot", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		data := systemData{
			layoutData: layoutData{Title: "System", Prefix: "/echo"},
		}
		require.NoError(t, pages.templates["system"].ExecuteTemplate(&body, "content", data))

		root := parseRenderedHTML(t, body.String())
		requireElement(t, root, "form", map[string]string{"method": "post", "action": "/echo/admin/system"})
		assert.Contains(t, body.String(), "No snapshot collected yet.")
		assert.NotContains(t, body.String(), "Shared database")
	})

	t.Run("distributed snapshot", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		data := systemData{
			layoutData: layoutData{Title: "System", Prefix: "/echo"},
			Snapshot: newSystemSnapshotView(system.Snapshot{
				At: time.Date(2026, 12, 16, 14, 35, 57, 0, time.UTC),
				Instances: []system.Instance{
					{
						Address:  "10.42.0.1:8081",
						Hostname: "echo-1",
						Roles:    []string{"server", "ingestion"},
						Version:  "dev",
						Samples: []system.Sample{
							{Name: "go_goroutines", Value: 42},
							{Name: "process_resident_memory_bytes", Value: 40583168},
							{Name: "echo_signal_reports_total", Labels: map[string]string{"kind": "ping"}, Value: 123},
						},
					},
					{Address: "10.42.0.2:8081", Error: "metrics unavailable"},
				},
				Database: &signal.OperationalSnapshot{Signals: 9, Alerting: 3, ExpiredLeases: 1},
			}),
		}
		require.NoError(t, pages.templates["system"].ExecuteTemplate(&body, "content", data))

		root := parseRenderedHTML(t, body.String())
		requireElement(t, root, "details", map[string]string{"class": "system-instance"})
		requireElement(t, root, "dl", map[string]string{"class": "system-samples"})
		requireElement(t, root, "dl", map[string]string{"class": "system-metrics"})
		assert.Contains(t, body.String(), "Instances (2)")
		assert.Contains(t, body.String(), `class="system-role">server</span>`)
		assert.Contains(t, body.String(), `class="system-role">ingestion</span>`)
		assert.Contains(t, body.String(), "system-metric-warning")
		assert.Contains(t, body.String(), "system-metric-danger")
		assert.Contains(t, body.String(), "metrics unavailable")
		assert.Contains(t, body.String(), `<dt title="go_goroutines">Goroutines</dt>`)
		assert.Contains(t, body.String(), "38.7 MiB")
		assert.Contains(t, body.String(), "Signal reports (kind: ping)")
		assert.NotContains(t, body.String(), "4.0583168e+07")
	})

	t.Run("incomplete snapshot", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		data := systemData{
			Snapshot: newSystemSnapshotView(system.Snapshot{
				At:      time.Now(),
				Warning: "incomplete discovery",
			}),
		}
		require.NoError(t, pages.templates["system"].ExecuteTemplate(&body, "content", data))

		assert.Contains(t, body.String(), "incomplete discovery")
		assert.Contains(t, body.String(), "No instances discovered.")
		assert.Contains(t, body.String(), "Database statistics unavailable.")
		assert.NotContains(t, body.String(), `class="system-metrics"`)
	})
}
