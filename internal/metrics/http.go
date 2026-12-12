package metrics

import (
	"cmp"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// InstrumentHTTP records request counts and latency using bounded route labels.
func (r *Registry) InstrumentHTTP(next http.Handler) http.Handler {
	if !r.isEnabled() {
		return next
	}

	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		started := time.Now()
		response := &statusWriter{ResponseWriter: w}

		next.ServeHTTP(response, request)

		status := response.status
		if status == 0 {
			status = http.StatusOK
		}

		// ServeMux versions can report a concrete path for automatic slash redirects.
		// Never use those paths as metric labels.
		pattern := request.Pattern
		if status == http.StatusTemporaryRedirect {
			pattern = ""
		}

		method, route := requestLabels(request.Method, pattern)
		r.httpRequests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
		r.httpDuration.WithLabelValues(method, route).Observe(time.Since(started).Seconds())
	})
}

// statusWriter captures the response code and preserves ResponseController support.
type statusWriter struct {
	// ResponseWriter forwards response operations to the underlying transport.
	http.ResponseWriter
	// status records the first final HTTP status code.
	status int
}

// Unwrap returns the underlying writer to http.ResponseController.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// WriteHeader records the final status, including a protocol switch that ends HTTP handling.
func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 && (status >= http.StatusOK || status == http.StatusSwitchingProtocols) {
		w.status = status
	}

	w.ResponseWriter.WriteHeader(status)
}

// Write records the implicit HTTP 200 status when writing the body.
func (w *statusWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}

	return w.ResponseWriter.Write(data)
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
