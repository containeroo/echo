package metrics

import (
	"fmt"
	"math"
)

// VerifyFallbackReasons checks complete and mutually exclusive attribution when reason metrics are exposed.
// Older servers without any of these series can still be measured.
func VerifyFallbackReasons(counters map[string]float64) error {
	var present int
	var total float64

	for _, key := range FallbackReasonCounters {
		value, ok := counters[key]
		if !ok {
			continue
		}

		if value < 0 || value != math.Trunc(value) || math.IsInf(value, 0) {
			return fmt.Errorf("invalid ingestion fallback counter: %s", key)
		}

		present++
		total += value
	}

	if present == 0 {
		return nil
	}

	fallback, ok := counters["echo_ingestion_fallback_pings_total"]

	if present != len(FallbackReasonCounters) || !ok || total != fallback {
		return fmt.Errorf("ingestion fallback reasons do not match total: %g attributed, %g total (%d/%d series)", total, fallback, present, len(FallbackReasonCounters))
	}
	return nil
}
