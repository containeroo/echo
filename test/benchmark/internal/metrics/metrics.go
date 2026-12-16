package metrics

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
)

// ReportCounter identifies Echo's committed successful report counter.
const ReportCounter = `echo_signal_reports_total{kind="ping"}`

// FallbackReasonCounters lists the bounded ingestion routing series.
var FallbackReasonCounters = [...]string{
	`echo_ingestion_fallback_reasons_total{reason="target_unavailable"}`,
	`echo_ingestion_fallback_reasons_total{reason="duplicate_target"}`,
	`echo_ingestion_fallback_reasons_total{reason="execution"}`,
	`echo_ingestion_fallback_reasons_total{reason="lifecycle"}`,
	`echo_ingestion_fallback_reasons_total{reason="ambiguous_address"}`,
	`echo_ingestion_fallback_reasons_total{reason="rollback"}`,
}

// DiagnosticCounters lists the fixed process-local counter and histogram series compared across the measured window.
var DiagnosticCounters = append([]string{
	"echo_db_pool_acquires_total",
	"echo_db_pool_acquire_duration_seconds_total",
	"echo_db_pool_empty_acquires_total",
	"echo_db_pool_empty_acquire_wait_seconds_total",
	"echo_db_pool_canceled_acquires_total",
	`echo_scheduler_cycles_total{outcome="success"}`,
	`echo_scheduler_cycles_total{outcome="error"}`,
	`echo_scheduler_wakeups_total{reason="notification"}`,
	`echo_scheduler_wakeups_total{reason="deadline"}`,
	`echo_scheduler_wakeups_total{reason="retry"}`,
	"echo_scheduler_processed_signals_total",
	"echo_scheduler_cycle_duration_seconds_count",
	"echo_scheduler_cycle_duration_seconds_sum",
	"echo_scheduler_process_duration_seconds_count",
	"echo_scheduler_process_duration_seconds_sum",
	"echo_scheduler_deadline_query_duration_seconds_count",
	"echo_scheduler_deadline_query_duration_seconds_sum",
	"process_cpu_seconds_total",
	"echo_ingestion_queue_wait_seconds_count",
	"echo_ingestion_queue_wait_seconds_sum",
	"echo_ingestion_batch_size_count",
	"echo_ingestion_batch_size_sum",
	"echo_ingestion_batch_duration_seconds_count",
	"echo_ingestion_batch_duration_seconds_sum",
	"echo_ingestion_batched_pings_total",
	"echo_ingestion_fallback_pings_total",
	"echo_ingestion_failed_pings_total",
	"echo_ingestion_rejected_pings_total",
	"echo_maintenance_cycle_duration_seconds_count",
	"echo_maintenance_cycle_duration_seconds_sum",
	`echo_maintenance_cycles_total{outcome="success"}`,
	`echo_maintenance_cycles_total{outcome="deferred"}`,
	`echo_maintenance_cycles_total{outcome="error"}`,
	`echo_maintenance_batch_duration_seconds_count{category="deliveries"}`,
	`echo_maintenance_batch_duration_seconds_sum{category="deliveries"}`,
	`echo_maintenance_deleted_rows_total{category="deliveries"}`,
	`echo_maintenance_batches_total{category="deliveries",outcome="success"}`,
	`echo_maintenance_batches_total{category="deliveries",outcome="deferred"}`,
	`echo_maintenance_batches_total{category="deliveries",outcome="error"}`,
	`echo_maintenance_batch_duration_seconds_count{category="events"}`,
	`echo_maintenance_batch_duration_seconds_sum{category="events"}`,
	`echo_maintenance_deleted_rows_total{category="events"}`,
	`echo_maintenance_batches_total{category="events",outcome="success"}`,
	`echo_maintenance_batches_total{category="events",outcome="deferred"}`,
	`echo_maintenance_batches_total{category="events",outcome="error"}`,
	`echo_maintenance_batch_duration_seconds_count{category="runs"}`,
	`echo_maintenance_batch_duration_seconds_sum{category="runs"}`,
	`echo_maintenance_deleted_rows_total{category="runs"}`,
	`echo_maintenance_batches_total{category="runs",outcome="success"}`,
	`echo_maintenance_batches_total{category="runs",outcome="deferred"}`,
	`echo_maintenance_batches_total{category="runs",outcome="error"}`,
	`echo_maintenance_batch_duration_seconds_count{category="pauses"}`,
	`echo_maintenance_batch_duration_seconds_sum{category="pauses"}`,
	`echo_maintenance_deleted_rows_total{category="pauses"}`,
	`echo_maintenance_batches_total{category="pauses",outcome="success"}`,
	`echo_maintenance_batches_total{category="pauses",outcome="deferred"}`,
	`echo_maintenance_batches_total{category="pauses",outcome="error"}`,
	`echo_maintenance_batch_duration_seconds_count{category="sessions"}`,
	`echo_maintenance_batch_duration_seconds_sum{category="sessions"}`,
	`echo_maintenance_deleted_rows_total{category="sessions"}`,
	`echo_maintenance_batches_total{category="sessions",outcome="success"}`,
	`echo_maintenance_batches_total{category="sessions",outcome="deferred"}`,
	`echo_maintenance_batches_total{category="sessions",outcome="error"}`,
	`echo_maintenance_batch_duration_seconds_count{category="pings"}`,
	`echo_maintenance_batch_duration_seconds_sum{category="pings"}`,
	`echo_maintenance_deleted_rows_total{category="pings"}`,
	`echo_maintenance_batches_total{category="pings",outcome="success"}`,
	`echo_maintenance_batches_total{category="pings",outcome="deferred"}`,
	`echo_maintenance_batches_total{category="pings",outcome="error"}`,
}, FallbackReasonCounters[:]...)

// Scrape reads the committed report counter and diagnostic series outside the admission window.
func Scrape(ctx context.Context, client *http.Client, url string) (map[string]float64, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("scrape metrics: %w", err)
	}

	defer response.Body.Close() // nolint:errcheck
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("metrics returned HTTP %d", response.StatusCode)
	}

	values := make(map[string]float64)
	scanner := bufio.NewScanner(response.Body)

	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 || strings.HasPrefix(fields[0], "#") {
			continue
		}

		value, err := strconv.ParseFloat(fields[1], 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}

		values[fields[0]] = value
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	value, ok := values[ReportCounter]
	if !ok || value < 0 || value != math.Trunc(value) || value >= math.Exp2(63) {
		return nil, errors.New("committed ping metric not found or invalid")
	}

	return values, nil
}

// Deltas returns nonnegative differences and rejects resets or disappearing series.
func Deltas(before, after map[string]float64) (map[string]float64, error) {
	deltas := make(map[string]float64)
	for _, key := range DiagnosticCounters {
		first, existsBefore := before[key]
		last, existsAfter := after[key]

		if !existsBefore && !existsAfter {
			continue
		}

		if !existsBefore || !existsAfter || first < 0 || last < first {
			return nil, fmt.Errorf("diagnostic counter changed unexpectedly: %s", key)
		}

		deltas[key] = last - first
	}

	return deltas, nil
}

// RequireDiagnostics ensures the isolated Echo fixture exposes the expected application counters.
func RequireDiagnostics(counters map[string]float64) error {
	for _, key := range DiagnosticCounters {
		// Optional collectors exist only on processes with batching or maintenance enabled.
		if !strings.HasPrefix(key, "echo_") || strings.HasPrefix(key, "echo_ingestion_") || strings.HasPrefix(key, "echo_maintenance_") {
			continue
		}

		if _, ok := counters[key]; !ok {
			return fmt.Errorf("required diagnostic counter not found: %s", key)
		}
	}

	return nil
}

// Ratio divides two present counters only when the denominator is positive.
func Ratio(values map[string]float64, numerator, denominator string) (float64, bool) {
	n, ok := values[numerator]
	d, exists := values[denominator]
	if !ok || !exists || d <= 0 {
		return 0, false
	}

	return n / d, true
}
