package system

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

// Instance describes a single process and its selected metric samples.
type Instance struct {
	// Address identifies the management target.
	Address string
	// Hostname identifies the process host.
	Hostname string
	// Roles lists configured runtime roles.
	Roles string
	// Version identifies the build.
	Version string
	// Error reports an unavailable scrape without leaking upstream details.
	Error string
	// Samples contains selected operational measurements.
	Samples []Sample
}

// Sample is one human-readable metric measurement.
type Sample struct {
	// Name identifies the measurement.
	Name string
	// Value is its formatted value.
	Value string
}

// scrapeLocal reads the process-local registry directly without HTTP exposition.
func (s *Service) scrapeLocal(ctx context.Context) Instance {
	failure := Instance{
		Address: "local",
		Error:   "metrics unavailable",
	}
	if s.local == nil || ctx.Err() != nil {
		return failure
	}

	gathered, err := s.local.Gather()
	if err != nil {
		return failure
	}

	families := make(map[string]*dto.MetricFamily, len(gathered))
	for _, family := range gathered {
		families[family.GetName()] = family
	}

	return instanceFromFamilies("local", families)
}

// scrape requests only instance metrics at the resolved IP, without redirects or proxies.
func (s *Service) scrape(ctx context.Context, address string) Instance {
	failure := Instance{
		Address: address,
		Error:   "metrics unavailable",
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+"/metrics?scope=instance", nil)
	if err != nil {
		return failure
	}

	req.Header.Set("Accept", "text/plain; version=0.0.4")

	response, err := s.client.Do(req)
	if err != nil {
		return failure
	}
	defer response.Body.Close() // nolint:errcheck

	if response.StatusCode != http.StatusOK {
		return failure
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return failure
	}

	return parse(address, bytes.NewReader(body))
}

// parse decodes remote Prometheus text using the standard exposition parser.
func parse(address string, reader io.Reader) Instance {
	parser := expfmt.NewTextParser(model.LegacyValidation)

	families, err := parser.TextToMetricFamilies(reader)
	if err != nil {
		return Instance{Address: address, Error: "invalid metrics response"}
	}

	return instanceFromFamilies(address, families)
}

// instanceFromFamilies maps process-local metric families to the dashboard model.
func instanceFromFamilies(address string, families map[string]*dto.MetricFamily) Instance {
	if len(families["echo_build_info"].GetMetric()) == 0 {
		return Instance{Address: address, Error: "not an Echo metrics endpoint"}
	}

	identity := infoLabels(families["echo_instance_info"])
	build := infoLabels(families["echo_build_info"])

	return Instance{
		Address:  address,
		Hostname: identity["hostname"],
		Roles:    identity["roles"],
		Version:  build["version"],
		Samples:  selectedSamples(families),
	}
}

// infoLabels reads the labels of a singleton information metric.
func infoLabels(family *dto.MetricFamily) map[string]string {
	metrics := family.GetMetric()
	if len(metrics) == 0 {
		return nil
	}

	labels := make(map[string]string, len(metrics[0].GetLabel()))
	for _, label := range metrics[0].GetLabel() {
		labels[label.GetName()] = label.GetValue()
	}

	return labels
}

// selectedSamples returns only the supported scalar metrics in display order.
func selectedSamples(families map[string]*dto.MetricFamily) []Sample {
	var samples []Sample
	for _, name := range []string{
		"process_start_time_seconds",
		"process_resident_memory_bytes",
		"process_cpu_seconds_total",
		"go_goroutines",
		"go_memstats_alloc_bytes",
		"echo_db_pool_connections",
		"echo_db_pool_max_connections",
		"echo_signal_reports_total",
		"echo_ingestion_batched_pings_total",
		"echo_ingestion_failed_pings_total",
		"echo_ingestion_rejected_pings_total",
		"echo_worker_leader",
		"echo_scheduler_cycles_total",
		"echo_delivery_outcomes_total",
		"echo_maintenance_cycles_total",
	} {
		family := families[name]
		if family == nil || !scalarMetric(family) {
			continue
		}

		for _, metric := range family.GetMetric() {
			samples = append(samples, formatSample(name, metric))
		}
	}

	return samples
}

// scalarMetric reports whether the family contains counters or gauges.
func scalarMetric(family *dto.MetricFamily) bool {
	return family.GetType() == dto.MetricType_COUNTER || family.GetType() == dto.MetricType_GAUGE
}

// formatSample formats a scalar metric together with its label dimensions.
func formatSample(name string, metric *dto.Metric) Sample {
	var label strings.Builder
	label.WriteString(name)

	for _, pair := range metric.GetLabel() {
		label.WriteString(" " + pair.GetName() + "=" + pair.GetValue())
	}

	value := metric.GetGauge().GetValue()
	if counter := metric.GetCounter(); counter != nil {
		value = counter.GetValue()
	}

	return Sample{
		Name:  label.String(),
		Value: strconv.FormatFloat(value, 'g', -1, 64),
	}
}
