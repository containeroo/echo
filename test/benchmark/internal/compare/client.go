package compare

import (
	"github.com/containeroo/echo/test/benchmark/internal/report"
)

// clientLocation treats pre-location reports as host runs.
func clientLocation(workload report.Workload) string {
	if workload.ClientLocation == "" {
		return "host"
	}
	return workload.ClientLocation
}

// compareClientEnvironment distinguishes scaling experiments from matched workload comparisons.
func (c *comparison) compareClientEnvironment(baseline, candidate report.Workload) {
	if baseline.Concurrency != candidate.Concurrency {
		c.output.Printf("Concurrency differs: %d vs %d; compare as a load-scaling experiment.\n", baseline.Concurrency, candidate.Concurrency)
	}

	first, last := clientLocation(baseline), clientLocation(candidate)
	c.output.Printf("Load clients: %s (%s) vs %s (%s)\n", first, baseline.Platform, last, candidate.Platform)

	if first != last || baseline.Platform != candidate.Platform {
		c.output.Println("Load client location or platform differs; compare as a networking/environment experiment.")
	}
}

// compareLoadClient prints comparable resource and connection metrics only when both reports provide them.
func (c *comparison) compareLoadClient(baseline, candidate report.Report) {
	first, last := baseline.Client, candidate.Client
	if first == nil || last == nil {
		c.output.Println("Load client resource comparison unavailable for at least one report.")
		return
	}

	if first.GOMAXPROCS != last.GOMAXPROCS {
		c.output.Printf("Load client GOMAXPROCS differs: %d vs %d\n", first.GOMAXPROCS, last.GOMAXPROCS)
	}

	if first.CPUSeconds != nil && last.CPUSeconds != nil {
		c.compareValue("Load client integrated CPU (%)", *first.CPUSeconds/baseline.ElapsedSeconds*100, *last.CPUSeconds/candidate.ElapsedSeconds*100)
	}

	if first.PeakRSSBytes != nil && last.PeakRSSBytes != nil {
		c.compareValue("Load client lifetime peak RSS (MiB)", float64(*first.PeakRSSBytes)/(1024*1024), float64(*last.PeakRSSBytes)/(1024*1024))
	}

	if first.FileLimit != nil && last.FileLimit != nil {
		c.output.Printf("Load client effective soft FD limits: %d vs %d\n", *first.FileLimit, *last.FileLimit)
	}

	c.compareValue("Load client new HTTP acquisitions /s", float64(first.NewConnections)/baseline.ElapsedSeconds, float64(last.NewConnections)/candidate.ElapsedSeconds)
	c.compareValue("Load client reused HTTP acquisitions /s", float64(first.ReusedConnections)/baseline.ElapsedSeconds, float64(last.ReusedConnections)/candidate.ElapsedSeconds)
	c.compareValue("Load client dial attempts /s", float64(first.DialAttempts)/baseline.ElapsedSeconds, float64(last.DialAttempts)/candidate.ElapsedSeconds)
}
