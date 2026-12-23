package endpoint

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/containeroo/echo/pkg/protocol"
)

// maxMetricBody allows ten observations and an escaped diagnostic.
const maxMetricBody = 16 * 1024

// isMetricReport leaves bodyless and ordinary text requests on the existing paths.
func isMetricReport(r *http.Request) bool {
	if r.Method != http.MethodPost || r.ContentLength == 0 {
		return false
	}

	media, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")

	return strings.EqualFold(strings.TrimSpace(media), "application/json")
}

// readMetricReport rejects null samples rather than interpreting them as zero.
func readMetricReport(r *http.Request, report protocol.RunReport) (protocol.RunReport, error) {
	if r.ContentLength > maxMetricBody {
		return report, protocol.ErrMessageTooLarge
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxMetricBody+1))
	if err != nil {
		return report, protocol.ErrInvalidMetrics
	}

	if len(body) > maxMetricBody {
		return report, protocol.ErrMessageTooLarge
	}

	var data struct {
		Metrics map[string]*float64 `json:"metrics"`
		Message string              `json:"message"`
	}

	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&data); err != nil {
		return report, protocol.ErrInvalidMetrics
	}

	if err := dec.Decode(new(any)); err != io.EOF {
		return report, protocol.ErrInvalidMetrics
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
