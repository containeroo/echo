package ingestion

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/containeroo/echo/pkg/protocol"
)

// maxMetricBody allows ten observations and an escaped diagnostic.
const maxMetricBody = 16 * 1024

// metricPayload preserves null samples until validation can distinguish them from zero.
type metricPayload struct {
	// Metrics contains the submitted observations.
	Metrics map[string]*float64 `json:"metrics"`
	// Message carries a failure diagnostic or success summary.
	Message string `json:"message"`
}

// readMetricReport rejects null samples rather than interpreting them as zero.
func readMetricReport(r *http.Request, report protocol.RunReport) (protocol.RunReport, error) {
	data, err := decodeMetricPayload(r)
	if err != nil {
		return report, err
	}

	report.Metrics = make(protocol.Metrics, len(data.Metrics))
	for name, v := range data.Metrics {
		if v == nil {
			return report, protocol.ErrInvalidMetrics
		}

		report.Metrics[name] = *v
	}

	switch report.Action {
	case protocol.RunFailure:
		report.FailureMessage = data.Message
	case protocol.RunSuccess:
		report.ExecutionSummary = data.Message
	}

	return report, report.Validate()
}

// decodeMetricPayload accepts one bounded JSON object, including for chunked requests.
func decodeMetricPayload(r *http.Request) (metricPayload, error) {
	if r.Body == nil || r.Body == http.NoBody {
		return metricPayload{}, protocol.ErrInvalidMetrics
	}

	if r.ContentLength > maxMetricBody {
		return metricPayload{}, protocol.ErrMessageTooLarge
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxMetricBody+1))
	if err != nil {
		return metricPayload{}, protocol.ErrInvalidMetrics
	}

	if len(body) > maxMetricBody {
		return metricPayload{}, protocol.ErrMessageTooLarge
	}

	var data metricPayload
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&data); err != nil {
		return metricPayload{}, protocol.ErrInvalidMetrics
	}

	if err := dec.Decode(new(any)); err != io.EOF {
		return metricPayload{}, protocol.ErrInvalidMetrics
	}

	return data, nil
}
