package protocol

import (
	"errors"
	"math"

	"github.com/containeroo/echo/pkg/ascii"
)

// MaxMetrics bounds the number of distinct measurements in one report and signal.
const MaxMetrics = 10

// MaxMetricName limits the length of an ASCII metric key.
const MaxMetricName = 64

// ErrInvalidMetrics covers bad samples and unconfigured keys without leaking signal settings.
var ErrInvalidMetrics = errors.New("invalid report metrics")

// Metrics contains the numeric observations supplied by one completed report.
type Metrics map[string]float64

// ValidMetricName accepts portable identifiers such as backup_size_bytes.
func ValidMetricName(name string) bool {
	if name == "" || len(name) > MaxMetricName {
		return false
	}

	return !ascii.IsDigit(name[0]) && ascii.All(name, ascii.IsAlphanumeric[byte], "_")
}

// ValidMetricValue excludes values that cannot be represented in JSON.
func ValidMetricValue(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// Validate rejects nonfinite values and reports that cannot finish an execution.
func (m Metrics) Validate(action RunAction) error {
	if m == nil {
		return nil
	}

	if action != RunSuccess && action != RunFailure {
		return ErrInvalidMetrics
	}

	if len(m) == 0 || len(m) > MaxMetrics {
		return ErrInvalidMetrics
	}

	for k, v := range m {
		if !ValidMetricName(k) || !ValidMetricValue(v) {
			return ErrInvalidMetrics
		}
	}

	return nil
}
