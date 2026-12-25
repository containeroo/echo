package frontend

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/internal/system"
)

const (
	// maxDisplayUnixTimestamp defines the max display unix timestamp.
	maxDisplayUnixTimestamp = 253402300800
	// bytesPerBinaryUnit defines the bytes per binary unit.
	bytesPerBinaryUnit = 1024
	// minDisplaySeconds defines the min display seconds.
	minDisplaySeconds = 0.00001
)

// systemSnapshotView contains the operational data presented by the System page.
type systemSnapshotView struct {
	// At records the collection time.
	At time.Time
	// Instances contains the formatted instance measurements.
	Instances []systemInstanceView
	// Database contains the shared database state when available.
	Database *signal.OperationalSnapshot
	// Warning describes incomplete collection.
	Warning string
}

// systemInstanceView contains identity information and display-ready measurements.
type systemInstanceView struct {
	// Address identifies the management target.
	Address string
	// Hostname identifies the process host.
	Hostname string
	// Roles lists configured runtime roles.
	Roles []string
	// Version identifies the build.
	Version string
	// Error describes an unavailable instance.
	Error string
	// Samples contains the measurements formatted for the browser.
	Samples []systemSampleView
}

// systemSampleView presents a measurement without changing its raw source.
type systemSampleView struct {
	// Name contains the original Prometheus metric and its label dimensions.
	Name string
	// Label contains the human-readable metric description.
	Label string
	// Value contains the formatted measurement and its unit.
	Value string
}

// systemMetricLabels maps collected metric names to dashboard descriptions.
var systemMetricLabels = map[string]string{
	"process_start_time_seconds":          "Process started",
	"process_resident_memory_bytes":       "Resident memory",
	"process_cpu_seconds_total":           "CPU time",
	"go_goroutines":                       "Goroutines",
	"go_memstats_alloc_bytes":             "Allocated memory",
	"echo_db_pool_connections":            "Database connections",
	"echo_db_pool_max_connections":        "Database connection limit",
	"echo_signal_reports_total":           "Signal reports",
	"echo_ingestion_batched_pings_total":  "Batched pings",
	"echo_ingestion_failed_pings_total":   "Failed pings",
	"echo_ingestion_rejected_pings_total": "Rejected pings",
	"echo_worker_leader":                  "Worker leadership",
	"echo_scheduler_cycles_total":         "Scheduler cycles",
	"echo_delivery_outcomes_total":        "Notification outcomes",
	"echo_maintenance_cycles_total":       "Maintenance cycles",
}

// newSystemSnapshotView converts a cached snapshot into browser presentation data.
func newSystemSnapshotView(snapshot system.Snapshot) systemSnapshotView {
	view := systemSnapshotView{
		At:        snapshot.At,
		Instances: make([]systemInstanceView, 0, len(snapshot.Instances)),
		Database:  snapshot.Database,
		Warning:   snapshot.Warning,
	}

	for _, instance := range snapshot.Instances {
		view.Instances = append(view.Instances, newSystemInstanceView(instance))
	}

	return view
}

// newSystemInstanceView formats one instance without modifying its samples.
func newSystemInstanceView(instance system.Instance) systemInstanceView {
	view := systemInstanceView{
		Address:  instance.Address,
		Hostname: instance.Hostname,
		Roles:    instance.Roles,
		Version:  instance.Version,
		Error:    instance.Error,
		Samples:  make([]systemSampleView, 0, len(instance.Samples)),
	}

	for _, sample := range instance.Samples {
		view.Samples = append(view.Samples, newSystemSampleView(sample))
	}

	return view
}

// newSystemSampleView creates a readable label and retains the original metric identity.
func newSystemSampleView(sample system.Sample) systemSampleView {
	label := cmp.Or(systemMetricLabels[sample.Name], sample.Name)

	keys := make([]string, 0, len(sample.Labels))
	for key := range sample.Labels {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	var dimensions, descriptions []string
	for _, key := range keys {
		value := sample.Labels[key]
		dimensions = append(dimensions, key+"="+strconv.Quote(value))
		descriptions = append(descriptions, key+": "+value)
	}

	name := sample.Name
	if len(dimensions) > 0 {
		name += "{" + strings.Join(dimensions, ",") + "}"
		label += " (" + strings.Join(descriptions, ", ") + ")"
	}

	return systemSampleView{
		Name:  name,
		Label: label,
		Value: formatSystemValue(sample.Name, sample.Value),
	}
}

// formatSystemValue applies metric-specific units only for the System page.
func formatSystemValue(name string, value float64) string {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "—"
	}

	switch name {
	case "process_start_time_seconds":
		if value < 0 || value >= maxDisplayUnixTimestamp { // Bound the timestamp to a four-digit year.
			return "—"
		}
		return formatTime(time.Unix(int64(value), 0))
	case "process_cpu_seconds_total":
		return formatSystemCPUTime(value)
	case "echo_worker_leader":
		switch value {
		case 1:
			return "Leader"
		case 0:
			return "Not leader"
		}
	}

	if strings.HasSuffix(name, "_bytes") {
		return formatSystemBytes(value)
	}

	return strconv.FormatFloat(value, 'f', -1, 64)
}

// formatSystemBytes presents memory measurements using binary units.
func formatSystemBytes(value float64) string {
	units := [...]string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	unit := 0
	for math.Abs(value) >= bytesPerBinaryUnit && unit < len(units)-1 {
		value /= bytesPerBinaryUnit
		unit++
	}

	if unit == 0 {
		return strconv.FormatFloat(value, 'f', -1, 64) + " B"
	}

	return fmt.Sprintf("%.1f %s", value, units[unit])
}

// formatSystemCPUTime presents cumulative CPU time without implying CPU utilization.
func formatSystemCPUTime(value float64) string {
	if value < 0 {
		return "—"
	}
	if value == 0 {
		return "0 s"
	}
	if value < 1 {
		if value < minDisplaySeconds {
			return "<0.01 ms"
		}
		return strconv.FormatFloat(value*1000, 'f', 2, 64) + " ms"
	}
	if value < 60 || value >= float64(math.MaxInt64)/float64(time.Second)-1 {
		return strconv.FormatFloat(value, 'f', 2, 64) + " s"
	}

	return compactDuration(time.Duration(value * float64(time.Second)).Round(time.Second))
}
