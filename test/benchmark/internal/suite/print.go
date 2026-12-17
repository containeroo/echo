package suite

import (
	"errors"
	"fmt"

	"github.com/containeroo/echo/test/benchmark/internal/report"
)

// label identifies all parameters that may differ between ingestion profiles.
func label(p report.IngestionSettings) string {
	if p.Size == 0 {
		return "synchronous"
	}
	return fmt.Sprintf("%5d %6s %7d %5d", p.Size, p.Delay, p.Workers, p.QueueSize)
}

// print ranks complete sets by median verified throughput.
func (c *comparison) print() error {
	if len(c.order) == 0 {
		return errors.Join(errors.New("no verified reports"), c.failure, c.out.Err())
	}

	winner, best := c.printThroughput()
	c.printResources()

	if c.failure == nil && len(c.order) > 1 {
		c.out.Printf("\nHighest median: %s (%.1f committed pings/s)\n", winnerName(winner), best)
	}

	return errors.Join(c.failure, c.out.Err())
}

// winnerName includes the queue budget when comparing otherwise identical settings.
func winnerName(p report.IngestionSettings) string {
	if p.Size == 0 {
		return "synchronous"
	}

	return fmt.Sprintf("%d / %s / workers=%d / queue=%d", p.Size, p.Delay, p.Workers, p.QueueSize)
}

// printThroughput compares median committed rates to the first selected profile.
func (c *comparison) printThroughput() (report.IngestionSettings, float64) {
	c.out.Println("\nCommitted pings/s and latency (ms)")
	c.out.Println("Batch  Delay Workers Queue Runs   Median/s      Min/s      Max/s    Change     p50     p95     p99     Committed")

	var baseline, best float64
	var winner report.IngestionSettings
	for i, p := range c.order {
		rows := c.groups[p]
		summary := summarizeThroughput(rows)
		rate := summary.median

		if i == 0 {
			baseline = rate
		}
		if rate > best {
			best = rate
			winner = p
		}

		change := fmt.Sprintf("%+.2f%%", 100*(rate/baseline-1))
		if i == 0 {
			change = "baseline"
		}

		c.out.Printf("%-26s %4d %10.1f %10.1f %10.1f %9s %7s %7s %7s %13d\n",
			label(p), len(rows), rate, summary.minimum, summary.maximum, change,
			formatMetric(latency(rows, "p50")),
			formatMetric(latency(rows, "p95")),
			formatMetric(latency(rows, "p99")),
			summary.committed,
		)
	}

	return winner, best
}

// printResources shows median per-run usage and batching measurements.
func (c *comparison) printResources() {
	c.out.Println("\nResource usage and ingestion")
	c.out.Println("Batch  Delay Workers Queue Echo CPU%  Peak MiB   PG CPU%  Peak MiB  Mean batch  Fallback%")
	for _, p := range c.order {
		rows := c.groups[p]
		c.out.Printf("%-26s %9s %9s %9s %9s %11s %10s\n",
			label(p), formatMetric(cpu(rows, "echo")), formatMetric(peak(rows, "echo")),
			formatMetric(cpu(rows, "postgres")), formatMetric(peak(rows, "postgres")),
			formatMetric(batchSize(rows)), formatMetric(fallback(rows)))
	}
}

// formatMetric distinguishes missing diagnostics from measured zeros.
func formatMetric(value float64, available bool) string {
	if !available {
		return "-"
	}

	return fmt.Sprintf("%.2f", value)
}
