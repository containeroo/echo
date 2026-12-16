package system

import (
	"bytes"
	"context"
	"io"
	"net/http"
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
	Roles []string
	// Version identifies the build.
	Version string
	// Error reports an unavailable scrape without leaking upstream details.
	Error string
	// Samples contains selected operational measurements.
	Samples []Sample
}

// Sample is one raw scalar metric measurement.
type Sample struct {
	// Name identifies the measurement.
	Name string
	// Labels contains the metric dimensions.
	Labels map[string]string
	// Value contains the raw numeric measurement.
	Value float64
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

// instanceFromFamilies maps process-local metric families to the snapshot model.
func instanceFromFamilies(address string, families map[string]*dto.MetricFamily) Instance {
	if len(families["echo_build_info"].GetMetric()) == 0 {
		return Instance{Address: address, Error: "not an Echo metrics endpoint"}
	}

	identity := infoLabels(families["echo_instance_info"])
	build := infoLabels(families["echo_build_info"])

	return Instance{
		Address:  address,
		Hostname: identity["hostname"],
		Roles:    strings.FieldsFunc(identity["roles"], func(r rune) bool { return r == ',' }),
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

	return metricLabels(metrics[0])
}

// metricLabels copies label dimensions without formatting them.
func metricLabels(metric *dto.Metric) map[string]string {
	if len(metric.GetLabel()) == 0 {
		return nil
	}

	labels := make(map[string]string, len(metric.GetLabel()))
	for _, label := range metric.GetLabel() {
		labels[label.GetName()] = label.GetValue()
	}

	return labels
}

// selectedSamples returns only the supported scalar metrics in a stable order.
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
			samples = append(samples, scalarSample(name, metric))
		}
	}

	return samples
}

// scalarMetric reports whether the family contains counters or gauges.
func scalarMetric(family *dto.MetricFamily) bool {
	return family.GetType() == dto.MetricType_COUNTER || family.GetType() == dto.MetricType_GAUGE
}

// scalarSample extracts a numeric measurement and its label dimensions.
func scalarSample(name string, metric *dto.Metric) Sample {
	value := metric.GetGauge().GetValue()
	if counter := metric.GetCounter(); counter != nil {
		value = counter.GetValue()
	}

	return Sample{
		Name:   name,
		Labels: metricLabels(metric),
		Value:  value,
	}
}
