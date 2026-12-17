package suite

import (
	"errors"
	"fmt"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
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
		rates := make([]float64, 0, len(rows))
		var committed int64
		for _, r := range rows {
			rates = append(rates, r.PingsPerSecond)
			committed += r.Committed
		}

		rate := median(rates)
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
			label(p), len(rows), rate, rates[0], rates[len(rates)-1], change,
			latency(rows, "p50"), latency(rows, "p95"), latency(rows, "p99"), committed)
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
			label(p), cpu(rows, "echo"), peak(rows, "echo"),
			cpu(rows, "postgres"), peak(rows, "postgres"),
			batchSize(rows), fallback(rows))
	}
}

// statistic requires observations for every repeat before reporting a median.
func statistic(rows []report.Report, get func(report.Report) (float64, bool)) string {
	values := make([]float64, 0, len(rows))
	for _, r := range rows {
		v, ok := get(r)
		if !ok {
			return "-"
		}
		values = append(values, v)
	}

	return fmt.Sprintf("%.2f", median(values))
}

// latency reports the median of per-run percentiles in milliseconds.
func latency(rows []report.Report, key string) string {
	return statistic(rows, func(r report.Report) (float64, bool) {
		v, ok := r.LatencyMillis[key]
		return v, ok
	})
}

// cpu summarizes mean CPU percentages across runs.
func cpu(rows []report.Report, role string) string {
	return statistic(rows, func(r report.Report) (float64, bool) {
		v, ok := r.Resources[role]
		return v.MeanCPUPercent, ok
	})
}

// peak summarizes per-run peak memory in MiB.
func peak(rows []report.Report, role string) string {
	return statistic(rows, func(r report.Report) (float64, bool) {
		v, ok := r.Resources[role]
		return float64(v.PeakMemoryBytes) / (1024 * 1024), ok
	})
}

// batchSize summarizes the observed number of requests per batch.
func batchSize(rows []report.Report) string {
	return statistic(rows, func(r report.Report) (float64, bool) {
		return metrics.Ratio(r.Counters, "echo_ingestion_batch_size_sum", "echo_ingestion_batch_size_count")
	})
}

// fallback reports individually processed requests as a percentage of successes.
func fallback(rows []report.Report) string {
	return statistic(rows, func(r report.Report) (float64, bool) {
		v, ok := r.Counters["echo_ingestion_fallback_pings_total"]
		return 100 * v / float64(r.Successful), ok
	})
}
