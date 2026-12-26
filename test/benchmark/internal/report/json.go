// Package report defines and persists verified benchmark results.
package report

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
)

const (
	// throughputTolerance defines the throughput tolerance.
	throughputTolerance = 0.001
)

// errUnverified prevents publishing or comparing results with inconsistent counters.
var errUnverified = errors.New("unsupported or unverified benchmark report")

// Read loads and validates the supported verified benchmark report format.
func Read(path string) (Report, error) {
	file, err := os.Open(path)
	if err != nil {
		return Report{}, err
	}
	defer file.Close() // nolint:errcheck
	var report Report
	decoder := json.NewDecoder(file)

	if err := decoder.Decode(&report); err != nil {
		return Report{}, err
	}

	if err := decoder.Decode(new(any)); err != io.EOF {
		return Report{}, errors.New("unexpected trailing benchmark report data")
	}

	if !report.verified() {
		return Report{}, errUnverified
	}
	return report, nil
}

// verified checks the schema and success accounting before publication or comparison.
func (r Report) verified() bool {
	if !r.burstMatchesWorkload() {
		return false
	}

	if r.SchemaVersion != SchemaVersion || !r.successMatchesCommitted() {
		return false
	}

	if !r.replicasMatchCommitted() || !r.timelineMatchesSuccessful() || !r.pingHistoryMatchesCommitted() {
		return false
	}

	if r.ElapsedSeconds <= 0 || r.PingsPerSecond <= 0 {
		return false
	}

	if r.Workload.OutageSignals > 0 && !r.verifiedOutage() {
		return false
	}

	if r.Workload.OutageSignals == 0 && r.Outage != nil {
		return false
	}

	return math.Abs(r.PingsPerSecond-float64(r.Successful)/r.ElapsedSeconds) <= throughputTolerance
}

// burstMatchesWorkload requires timings and one commit per scheduled signal for bursts.
func (r Report) burstMatchesWorkload() bool {
	if !r.Workload.Burst {
		return r.Burst == nil
	}

	return r.Burst != nil && r.Committed == int64(r.Workload.Signals)
}

// pingHistoryMatchesCommitted verifies durable history and optional age-pruning accounting.
func (r Report) pingHistoryMatchesCommitted() bool {
	if !r.ExpiredHistoryMatchesPruned() {
		return false
	}

	if r.PingHistory == nil {
		return true
	}

	before, after := r.PingHistory.Before, r.PingHistory.After

	switch r.Workload.HistoryModel {
	case "ring-1", "ring-8", "ring-16", "ring-32", "ring-64":
		if !validRingBoundary(before, r.Workload) || !validRingBoundary(after, r.Workload) {
			return false
		}
	default:
		if before.Overwritten != 0 || after.Overwritten != 0 {
			return false
		}
	}

	if before.Overwritten < 0 || after.Overwritten < before.Overwritten {
		return false
	}

	return before.Retained >= 0 &&
		before.Pruned >= 0 &&
		after.Retained >= 0 &&
		after.Pruned >= before.Pruned &&
		after.Total()-before.Total() == r.Committed
}

// ExpiredHistoryMatchesPruned verifies exact age-retention accounting without requiring a complete drain.
func (r Report) ExpiredHistoryMatchesPruned() bool {
	if r.Workload.ExpiredHistoryPerSignal == 0 {
		return true
	}

	if r.PingHistory == nil || r.Workload.PingHistoryLimit != 0 {
		return false
	}

	before, after := r.PingHistory.Before, r.PingHistory.After
	if before.Expired == nil || after.Expired == nil {
		return false
	}

	expected := int64(r.Workload.Signals) * int64(r.Workload.ExpiredHistoryPerSignal)
	return expected > 0 &&
		*before.Expired == expected &&
		before.Pruned == 0 &&
		*after.Expired >= 0 &&
		*after.Expired <= *before.Expired &&
		*before.Expired-*after.Expired == after.Pruned-before.Pruned
}

// timelineMatchesSuccessful verifies optional completion buckets without requiring them in older reports.
func (r Report) timelineMatchesSuccessful() bool {
	if r.SuccessfulPerSecond == nil {
		return r.MeasurementStartedAt == nil
	}

	if r.MeasurementStartedAt == nil || r.MeasurementStartedAt.IsZero() {
		return false
	}

	remaining := r.Successful

	for _, count := range r.SuccessfulPerSecond {
		if count < 0 || count > remaining {
			return false
		}
		remaining -= count
	}

	return remaining == 0
}

// replicasMatchCommitted validates per-replica totals when the report includes them.
func (r Report) replicasMatchCommitted() bool {
	if r.ReplicaAcknowledgements == nil {
		return true
	} // Older reports only recorded the total.

	remaining := r.Committed
	for _, count := range r.ReplicaAcknowledgements {
		if count <= 0 || count > remaining {
			return false
		}
		remaining -= count
	}

	return remaining == 0
}

// Write replaces the requested JSON file atomically after a successful benchmark.
func Write(path string, report Report) error {
	if !report.verified() {
		return errUnverified
	}
	return writeJSON(path, report)
}

// writeJSON atomically replaces the destination after the caller validates the report.
func writeJSON(path string, report Report) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".echo-benchmark-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name()) // nolint:errcheck

	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")

	if err := encoder.Encode(report); err != nil {
		_ = file.Close()
		return err
	}

	if err := file.Close(); err != nil {
		return err
	}

	return os.Rename(file.Name(), path)
}

// validRingBoundary requires inline replacement without count sweeps or excess rows.
func validRingBoundary(counts PingHistoryCounts, workload Workload) bool {
	return workload.PingHistoryLimit > 0 &&
		counts.Pruned == 0 &&
		counts.Excess != nil &&
		*counts.Excess == 0 &&
		counts.Retained <= int64(workload.Signals)*int64(workload.PingHistoryLimit)
}

// successMatchesCommitted requires every acknowledged request to be durably committed without failures.
func (r Report) successMatchesCommitted() bool {
	return r.Successful > 0 && r.Failed == 0 && r.Committed == r.Successful
}
