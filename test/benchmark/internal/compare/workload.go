package compare

import (
	"fmt"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// compatibleWorkloads reports whether both runs used the same load and database environment.
func compatibleWorkloads(baseline, candidate benchreport.Workload) bool {
	// Scaling experiments vary client placement, concurrency and connection budgets.
	baseline.Concurrency, candidate.Concurrency = 0, 0
	baseline.Platform, candidate.Platform = "", ""
	baseline.ClientLocation, candidate.ClientLocation = "", ""
	baseline.DatabaseConnections = 0
	candidate.DatabaseConnections = 0
	// Planner diagnostics leave the request schedule unchanged.
	baseline.AnalyzeAfterWarmup = false
	candidate.AnalyzeAfterWarmup = false
	baseline.ExplainSampleRate = 0
	candidate.ExplainSampleRate = 0

	baseline.HistoryModel, candidate.HistoryModel = "", ""
	baseline.EventAgeIndex, candidate.EventAgeIndex = "", ""
	baseline.PingHistoryLimit, candidate.PingHistoryLimit = 0, 0
	return baseline == candidate
}

// compareHistoryModels reports differences in history storage and retention.
func (c *comparison) compareHistoryModels(baseline, candidate benchreport.Workload) {
	if baseline.HistoryModel != candidate.HistoryModel {
		c.output.Printf("History storage models differ (%s vs %s).\n", baseline.HistoryModel, candidate.HistoryModel)
	}
	if baseline.PingHistoryLimit != candidate.PingHistoryLimit {
		c.output.Printf("Ping retention limits differ: %d vs %d (0 disables fixture cleanup).\n", baseline.PingHistoryLimit, candidate.PingHistoryLimit)
	}
}

// compareConnectionBudgets reports configured pool limits and warns about unequal or unknown budgets.
func (c *comparison) compareConnectionBudgets(baseline, candidate int) {
	c.output.Printf("Database connection budgets: %d vs %d (0 = unspecified)\n", baseline, candidate)
	if baseline != candidate || baseline == 0 {
		c.output.Println("Database connection budgets differ or are unspecified; compare with care.")
	}
}

// comparePlannerDiagnostics warns when either run changes planner statistics or instruments live queries.
func (c *comparison) comparePlannerDiagnostics(baseline, candidate benchreport.Workload) {
	if baseline.AnalyzeAfterWarmup != candidate.AnalyzeAfterWarmup {
		c.output.Println("Post-warmup ANALYZE settings differ; compare as a planner experiment.")
	}
	if baseline.ExplainSampleRate > 0 || candidate.ExplainSampleRate > 0 {
		c.output.Printf("Live plan sampling fractions: %g vs %g; instrumentation affects throughput.\n", baseline.ExplainSampleRate, candidate.ExplainSampleRate)
	}
}

// compareIngestion prints the fixture settings and the observed candidate batch efficiency.
func (c *comparison) compareIngestion(baseline, candidate benchreport.Report) {
	if baseline.Ingestion == nil && candidate.Ingestion == nil {
		return
	}
	c.output.Printf("Ingestion: %s vs %s\n", ingestionDescription(baseline.Ingestion), ingestionDescription(candidate.Ingestion))

	c.printMeanBatchSize("Baseline", baseline)
	c.printMeanBatchSize("Candidate", candidate)
}

// printMeanBatchSize reports the measured batch size when batching was enabled.
func (c *comparison) printMeanBatchSize(label string, r benchreport.Report) {
	if r.Ingestion == nil {
		return
	}

	size, ok := metrics.MeanBatchSize.Value(r.Counters)
	if !ok {
		return
	}

	c.output.Printf("%s mean collected batch size: %.2f\n", label, size)
}

// ingestionDescription formats the configured per-replica batch settings.
func ingestionDescription(config *benchreport.IngestionSettings) string {
	if config == nil {
		return "synchronous"
	}
	return fmt.Sprintf("size=%d delay=%s workers=%d queue=%d", config.Size, config.Delay, config.Workers, config.QueueSize)
}

// compareProfiling warns when sampling overhead makes the results diagnostic rather than throughput baselines.
func (c *comparison) compareProfiling(baseline, candidate *benchreport.Profile) {
	if baseline != nil || candidate != nil {
		c.output.Println("Runtime profiling was enabled in at least one run; do not use profiled runs as throughput baselines.")
	}
}

// compareDeployment identifies revisions and resource budgets before comparing measured values.
func (c *comparison) compareDeployment(baseline, candidate benchreport.Report) {
	c.output.Printf(
		"Baseline: %s (%d ingestion listeners) | Candidate: %s (%d ingestion listeners)\n",
		baseline.Revision,
		max(1, len(baseline.ReplicaAcknowledgements)),
		candidate.Revision,
		max(1, len(candidate.ReplicaAcknowledgements)),
	)
	if baseline.Topology != "" || candidate.Topology != "" {
		c.output.Printf(
			"Layouts: %s (%d processes, CPU %s, memory %s per process) | %s (%d processes, CPU %s, memory %s per process)\n",
			baseline.Topology, baseline.ProcessCount, baseline.CPUsPerProcess, baseline.MemoryPerProcess,
			candidate.Topology, candidate.ProcessCount, candidate.CPUsPerProcess, candidate.MemoryPerProcess)
		if !matchingResourceBudgets(baseline, candidate) {
			c.output.Println("Resource budgets differ or are unspecified; compare with care.")
		}
	}
}

// matchingResourceBudgets requires known, equal per-process resource limits and process counts.
func matchingResourceBudgets(baseline, candidate benchreport.Report) bool {
	if baseline.CPUsPerProcess == "" || baseline.MemoryPerProcess == "" {
		return false
	}
	return baseline.ProcessCount == candidate.ProcessCount &&
		baseline.CPUsPerProcess == candidate.CPUsPerProcess &&
		baseline.MemoryPerProcess == candidate.MemoryPerProcess
}
