package harness

import (
	_ "embed"
	"fmt"
	"os"
	"text/tabwriter"
	"text/template"

	"github.com/containeroo/echo/test/benchmark/internal/config"
)

// printConfiguration prints the effective fixture settings before allocating resources.
func (h harness) printConfiguration() {
	s := h.settings
	rows := []struct{ Label, Value string }{
		{"Deployment", fmt.Sprintf("%s / %d processes", s.Layout, s.Replicas)},
		{"Echo CPU / memory per process", fmt.Sprintf("%s / %s", setting(s.CPUs), setting(s.Memory))},
		{"PostgreSQL image", s.PostgresImage},
		{"PostgreSQL CPU / memory", fmt.Sprintf("%s / %s", setting(s.PostgresCPUs), setting(s.PostgresMemory))},
		{"Database pool", fmt.Sprintf("%d total / %d per process", s.Connections, s.Connections/s.Replicas)},
		{"Shared / WAL buffers / max WAL", fmt.Sprintf("%s / %s / %s", setting(s.SharedBuffers), setting(s.WALBuffers), setting(s.MaxWAL))},
		{"WAL compression / checkpoint / max connections", fmt.Sprintf("%s / %s / %s", setting(string(s.WALCompression)), setting(s.Checkpoint), setting(s.MaxConnections))},
		{"Signals / clients", fmt.Sprintf("%d / %d", s.Signals, s.Concurrency)},
		{"Duration / warmup", fmt.Sprintf("%s / %s", s.Duration, s.Warmup)},
		{"Load generator", string(s.Location)},
		{"Report mode", string(config.EffectiveReport(s.Report, s.Summary))},
		{"Ingestion batch / delay", fmt.Sprintf("%d / %s", s.BatchSize, s.BatchDelay)},
		{"Ingestion workers / queue", fmt.Sprintf("%d / %d", s.Workers, s.QueueSize)},
		{"Scheduler batch size", fmt.Sprintf("%d", s.SchedulerBatchSize)},
		{"History / expired / limit", fmt.Sprintf("%d / %d / %d", s.History, s.ExpiredHistory, s.PingLimit)},
		{"Event age index", fmt.Sprintf("%s / scatter=%t", s.EventIndex, s.ScatterHistory)},
		{"Burst / outage signals", fmt.Sprintf("%t / %d", s.Burst, s.Outage)},
		{"Diagnostics / interval", fmt.Sprintf("%t / %s", s.Diagnostics, s.DiagnosticsInterval)},
		{"Analyze / explain", fmt.Sprintf("%t / %t", s.Analyze, s.Explain)},
	}

	columns := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	if err := configurationTemplate.Execute(columns, rows); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}

	if err := columns.Flush(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

// configurationTemplate defines the effective configuration layout.
var configurationTemplate = template.Must(template.New("configuration").Parse(configurationSource))

//go:embed configuration.txt.tmpl
var configurationSource string

// setting displays an unset override as the underlying default.
func setting(value string) string {
	if value == "" {
		return "default"
	}
	return value
}
