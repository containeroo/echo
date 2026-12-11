package benchmark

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

// reportMetric identifies Echo's committed successful report counter.
const reportMetric = `echo_signal_reports_total{kind="ping"}`

// diagnosticCounters lists the fixed process-local counter and histogram series compared across the measured window.
var diagnosticCounters = []string{
	"echo_db_pool_acquires_total", "echo_db_pool_acquire_duration_seconds_total",
	"echo_db_pool_empty_acquires_total", "echo_db_pool_empty_acquire_wait_seconds_total", "echo_db_pool_canceled_acquires_total",
	`echo_scheduler_cycles_total{outcome="success"}`, `echo_scheduler_cycles_total{outcome="error"}`,
	`echo_scheduler_wakeups_total{reason="notification"}`, `echo_scheduler_wakeups_total{reason="deadline"}`, `echo_scheduler_wakeups_total{reason="retry"}`,
	"echo_scheduler_processed_signals_total", "echo_scheduler_cycle_duration_seconds_count", "echo_scheduler_cycle_duration_seconds_sum",
	"echo_scheduler_process_duration_seconds_count", "echo_scheduler_process_duration_seconds_sum",
	"echo_scheduler_deadline_query_duration_seconds_count", "echo_scheduler_deadline_query_duration_seconds_sum",
	"process_cpu_seconds_total",
}

// scrapeMetrics reads the committed report counter and diagnostic series outside the admission window.
func scrapeMetrics(ctx context.Context, client *http.Client, url string) (map[string]float64, error) {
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

	value, ok := values[reportMetric]
	if !ok || value < 0 || value != math.Trunc(value) || value >= math.Exp2(63) {
		return nil, errors.New("committed ping metric not found or invalid")
	}

	return values, nil
}

// counterDeltas returns nonnegative differences and rejects resets or disappearing series.
func counterDeltas(before, after map[string]float64) (map[string]float64, error) {
	deltas := make(map[string]float64)
	for _, key := range diagnosticCounters {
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

// requireDiagnostics ensures the isolated Echo fixture exposes the expected application counters.
func requireDiagnostics(counters map[string]float64) error {
	for _, key := range diagnosticCounters {
		if !strings.HasPrefix(key, "echo_") {
			continue
		}

		if _, ok := counters[key]; !ok {
			return fmt.Errorf("required diagnostic counter not found: %s", key)
		}
	}

	return nil
}

// counterRatio divides two present counters only when the denominator is positive.
func counterRatio(values map[string]float64, numerator, denominator string) (float64, bool) {
	n, ok := values[numerator]
	d, exists := values[denominator]
	if !ok || !exists || d <= 0 {
		return 0, false
	}

	return n / d, true
}
