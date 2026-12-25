package metrics

import (
	"errors"
	"fmt"
)

// VerifyBatchCounters confirms the fixture actually used the batcher and accounted for every committed ping.
func VerifyBatchCounters(counters map[string]float64, committed int64) error {
	batched, hasBatched := counters["echo_ingestion_batched_pings_total"]
	fallback, hasFallback := counters["echo_ingestion_fallback_pings_total"]
	if !hasBatched || !hasFallback || batched+fallback != float64(committed) {
		return errors.New("ingestion batch counters do not match committed pings")
	}
	if counters["echo_ingestion_batch_size_count"] <= 0 || counters["echo_ingestion_batch_size_sum"] != float64(committed) {
		return errors.New("ingestion batch collection counters do not match committed pings")
	}
	if counters["echo_ingestion_failed_pings_total"] != 0 || counters["echo_ingestion_rejected_pings_total"] != 0 {
		return errors.New("ingestion batch counters contain failed or rejected pings")
	}
	return VerifyFallbackReasons(counters)
}

// MergeObserverCounters adds non-ingestion diagnostics without treating them as acknowledged pings.
func MergeObserverCounters(before, after []map[string]float64, counters map[string]float64, diagnostics bool) error {
	if len(before) != len(after) {
		return errors.New("observer snapshot counts differ")
	}
	for i, first := range before {
		last := after[i]
		if last[ReportCounter] != first[ReportCounter] {
			return fmt.Errorf("observer %d unexpectedly committed ping reports", i+1)
		}

		if err := mergeCounterDeltas(counters, first, last, diagnostics); err != nil {
			return err
		}
	}
	return nil
}

// VerifyReplicaCounters checks each listener independently before combining diagnostic deltas.
func VerifyReplicaCounters(
	before,
	after []map[string]float64,
	acknowledged []int64,
	diagnostics bool,
) (int64, map[string]float64, error) {
	if len(before) != len(after) || len(before) != len(acknowledged) {
		return 0, nil, errors.New("replica snapshot and acknowledgement counts differ")
	}
	var committed int64
	counters := make(map[string]float64)
	for i, first := range before {
		last := after[i]
		count := int64(last[ReportCounter]) - int64(first[ReportCounter])
		if count != acknowledged[i] || count <= 0 {
			return 0, nil, fmt.Errorf(
				"replica %d committed count %d differs from HTTP acknowledgements or received no traffic (%d)",
				i+1,
				count,
				acknowledged[i],
			)
		}

		if err := mergeCounterDeltas(counters, first, last, diagnostics); err != nil {
			return 0, nil, err
		}

		committed += count
	}
	return committed, counters, nil
}

// mergeCounterDeltas validates one process's counters before adding its diagnostic deltas.
func mergeCounterDeltas(counters, before, after map[string]float64, diagnostics bool) error {
	deltas, err := Deltas(before, after)
	if err != nil {
		return err
	}

	if diagnostics {
		if err := RequireDiagnostics(deltas); err != nil {
			return err
		}
	}

	for key, delta := range deltas {
		counters[key] += delta
	}
	return nil
}
