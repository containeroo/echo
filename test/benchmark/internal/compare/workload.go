package compare

import (
	"fmt"
	"io"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// compatibleWorkloads reports whether both runs used the same load and database environment.
func compatibleWorkloads(baseline, candidate benchreport.Workload) bool {
	// Pool limits describe deployment resources and may intentionally differ in scaling experiments.
	// Concurrency and client placement can intentionally differ in scaling experiments.
	baseline.Concurrency, candidate.Concurrency = 0, 0
	baseline.Platform, candidate.Platform = "", ""
	baseline.ClientLocation, candidate.ClientLocation = "", ""
	baseline.DatabaseConnections = 0
	candidate.DatabaseConnections = 0
	// These are diagnostic interventions, not changes to the generated request workload.
	baseline.AnalyzeAfterWarmup = false
	candidate.AnalyzeAfterWarmup = false
	baseline.ExplainSampleRate = 0
	candidate.ExplainSampleRate = 0

	baseline.HistoryModel, candidate.HistoryModel = "", ""
	baseline.EventAgeIndex, candidate.EventAgeIndex = "", ""
	baseline.PingHistoryLimit, candidate.PingHistoryLimit = 0, 0
	return baseline == candidate
}

// compareHistoryModels identifies retention and storage changes that may intentionally differ.
func compareHistoryModels(output io.Writer, baseline, candidate benchreport.Workload) {
	if baseline.HistoryModel != candidate.HistoryModel {
		_, _ = fmt.Fprintln(output, "History storage models differ; compare as a history optimization experiment.")
	}
	if baseline.PingHistoryLimit != candidate.PingHistoryLimit {
		_, _ = fmt.Fprintf(output, "Ping retention limits differ: %d vs %d (0 disables fixture cleanup).\n", baseline.PingHistoryLimit, candidate.PingHistoryLimit)
	}
}

// compareConnectionBudgets reports configured pool limits and warns about unequal or unknown budgets.
func compareConnectionBudgets(output io.Writer, baseline, candidate int) {
	_, _ = fmt.Fprintf(output, "Database connection budgets: %d vs %d (0 = unspecified)\n", baseline, candidate)
	if baseline != candidate || baseline == 0 {
		_, _ = fmt.Fprintln(output, "Database connection budgets differ or are unspecified; compare with care.")
	}
}

// comparePlannerDiagnostics warns when either run changes planner statistics or instruments live queries.
func comparePlannerDiagnostics(output io.Writer, baseline, candidate benchreport.Workload) {
	if baseline.AnalyzeAfterWarmup != candidate.AnalyzeAfterWarmup {
		_, _ = fmt.Fprintln(output, "Post-warmup ANALYZE settings differ; compare as a planner experiment.")
	}
	if baseline.ExplainSampleRate > 0 || candidate.ExplainSampleRate > 0 {
		_, _ = fmt.Fprintf(output, "Live plan sampling fractions: %g vs %g; instrumentation affects throughput.\n", baseline.ExplainSampleRate, candidate.ExplainSampleRate)
	}
}

// compareIngestion prints the fixture settings and the observed candidate batch efficiency.
func compareIngestion(output io.Writer, baseline, candidate benchreport.Report) {
	if baseline.Ingestion == nil && candidate.Ingestion == nil {
		return
	}
	_, _ = fmt.Fprintf(output, "Ingestion: %s vs %s\n", ingestionDescription(baseline.Ingestion), ingestionDescription(candidate.Ingestion))
	for _, entry := range []struct {
		label  string
		report benchreport.Report
	}{{"Baseline", baseline}, {"Candidate", candidate}} {
		if entry.report.Ingestion == nil {
			continue
		}
		if size, ok := metrics.Ratio(entry.report.Counters, "echo_ingestion_batch_size_sum", "echo_ingestion_batch_size_count"); ok {
			_, _ = fmt.Fprintf(output, "%s mean collected batch size: %.2f\n", entry.label, size)
		}
	}
}

// ingestionDescription formats the configured per-replica batch settings.
func ingestionDescription(config *benchreport.IngestionSettings) string {
	if config == nil {
		return "synchronous"
	}
	return fmt.Sprintf("size=%d delay=%s workers=%d queue=%d", config.Size, config.Delay, config.Workers, config.QueueSize)
}

// compareProfiling warns when sampling overhead makes the results diagnostic rather than throughput baselines.
func compareProfiling(output io.Writer, baseline, candidate *benchreport.Profile) {
	if baseline != nil || candidate != nil {
		_, _ = fmt.Fprintln(output, "Runtime profiling was enabled in at least one run; do not use profiled runs as throughput baselines.")
	}
}

// compareDeployment identifies revisions and resource budgets before comparing measured values.
func compareDeployment(output io.Writer, baseline, candidate benchreport.Report) {
	_, _ = fmt.Fprintf(
		output,
		"Baseline: %s (%d ingestion listeners) | Candidate: %s (%d ingestion listeners)\n",
		baseline.Revision,
		max(1, len(baseline.ReplicaAcknowledgements)),
		candidate.Revision,
		max(1, len(candidate.ReplicaAcknowledgements)),
	)
	if baseline.Topology != "" || candidate.Topology != "" {
		_, _ = fmt.Fprintf(output, "Layouts: %s (%d processes, CPU %s, memory %s per process) | %s (%d processes, CPU %s, memory %s per process)\n",
			baseline.Topology, baseline.ProcessCount, baseline.CPUsPerProcess, baseline.MemoryPerProcess,
			candidate.Topology, candidate.ProcessCount, candidate.CPUsPerProcess, candidate.MemoryPerProcess)
		if baseline.ProcessCount != candidate.ProcessCount || baseline.CPUsPerProcess != candidate.CPUsPerProcess || baseline.MemoryPerProcess != candidate.MemoryPerProcess || baseline.CPUsPerProcess == "" || baseline.MemoryPerProcess == "" {
			_, _ = fmt.Fprintln(output, "Resource budgets differ or are unspecified; compare with care.")
		}
	}
}
