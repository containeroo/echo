package metrics

import (
	"os"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
)

// RegisterInstance publishes immutable process identity and configured roles.
func (r *Registry) RegisterInstance(roles []string) {
	if !r.isEnabled() {
		return
	}

	hostname, _ := os.Hostname()
	info := prometheus.NewGauge(prometheus.GaugeOpts{
		Name:        "echo_instance_info",
		Help:        "Echo instance identity and configured roles.",
		ConstLabels: prometheus.Labels{"hostname": hostname, "roles": strings.Join(roles, ",")},
	})
	info.Set(1)

	r.registry.MustRegister(info)
}

// InstanceGatherer exposes only process-local collectors for on-demand inspection.
func (r *Registry) InstanceGatherer() prometheus.Gatherer {
	if !r.isEnabled() {
		return nil
	}

	return r.registry
}
