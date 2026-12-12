package metrics

import (
	"cmp"
	"net/http"
	"strconv"
	"strings"
	"time"

	httpkitresponse "github.com/containeroo/httpkit/response"
	"github.com/prometheus/client_golang/prometheus"
)

// ordinaryPingPattern is the method-independent ServeMux pattern for ordinary pings.
const ordinaryPingPattern = "/ping/{id}"

// httpMetricHandles holds prebound collectors for one successful HTTP request series.
type httpMetricHandles struct {
	// requests counts completed successful requests.
	requests prometheus.Counter
	// duration measures elapsed request processing time.
	duration prometheus.Observer
}

// observe records a request without resolving vector labels again.
func (m httpMetricHandles) observe(seconds float64) {
	m.requests.Inc()
	m.duration.Observe(seconds)
}

// bindPingSuccessMetrics resolves the fixed successful ping series before serving traffic.
func (r *Registry) bindPingSuccessMetrics() map[string]httpMetricHandles {
	metrics := make(map[string]httpMetricHandles, 2)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		metrics[method] = httpMetricHandles{
			requests: r.httpRequests.WithLabelValues(method, ordinaryPingPattern, "200"),
			duration: r.httpDuration.WithLabelValues(method, ordinaryPingPattern),
		}
	}
	return metrics
}

// InstrumentHTTP records request counts and latency using bounded route labels.
func (r *Registry) InstrumentHTTP(next http.Handler) http.Handler {
	if !r.isEnabled() {
		return next
	}

	pingMetrics := r.bindPingSuccessMetrics()

	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		started := time.Now()
		response, ok := w.(*httpkitresponse.RequestWriter)
		if !ok {
			response = httpkitresponse.NewRequestWriter(w, request)
		}

		next.ServeHTTP(response, request)

		status := response.Status
		if status == 0 {
			status = http.StatusOK
		}

		if status == http.StatusOK && request.Pattern == ordinaryPingPattern {
			if handles, ok := pingMetrics[request.Method]; ok {
				handles.observe(time.Since(started).Seconds())
				return
			}
		}

		r.recordHTTP(request, status, started)
	})
}

// recordHTTP resolves labels for errors and routes outside the ordinary successful ping path.
func (r *Registry) recordHTTP(request *http.Request, status int, started time.Time) {
	// ServeMux versions can report a concrete path for automatic slash redirects.
	// Never use those paths as metric labels.
	pattern := request.Pattern
	if status == http.StatusTemporaryRedirect {
		pattern = ""
	}

	method, route := requestLabels(request.Method, pattern)
	r.httpRequests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
	r.httpDuration.WithLabelValues(method, route).Observe(time.Since(started).Seconds())
}

// requestLabels returns bounded labels and never uses a raw request path.
func requestLabels(requestMethod, pattern string) (method, route string) {
	method = metricMethod(requestMethod)
	route = strings.TrimSpace(pattern)

	if _, path, ok := strings.Cut(route, " "); ok {
		route = strings.TrimSpace(path)
	}

	if route == "/ping/" || route == "/ping" {
		route = ""
	}

	return method, cmp.Or(route, "unmatched")
}

// metricMethod limits caller-controlled HTTP methods to a fixed label vocabulary.
func metricMethod(method string) string {
	switch method {
	case http.MethodGet,
		http.MethodHead,
		http.MethodPost,
		http.MethodPut,
		http.MethodDelete,
		http.MethodConnect,
		http.MethodOptions,
		http.MethodTrace,
		http.MethodPatch:
		return method
	default:
		return "OTHER"
	}
}
