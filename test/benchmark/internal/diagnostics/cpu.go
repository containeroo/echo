package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/report"
	"github.com/containeroo/echo/test/internal/docker"
)

// cpuSnapshot stores cumulative cgroup CPU counters and the local read timestamp.
type cpuSnapshot struct {
	// at is the midpoint of the diagnostic command.
	at time.Time
	// usage is cumulative CPU time in microseconds.
	usage int64
	// throttled is cumulative throttling time in microseconds.
	throttled int64
	// periods counts throttled scheduling periods.
	periods int64
}

// readCPU reads actual CPU counters inside the PostgreSQL container's cgroup v2 namespace.
func readCPU(ctx context.Context, container string) (cpuSnapshot, error) {
	start := time.Now()

	output, err := docker.Output(ctx, "exec", container, "cat", "/sys/fs/cgroup/cpu.stat")
	if err != nil {
		return cpuSnapshot{}, fmt.Errorf("extended diagnostics require PostgreSQL container cgroup v2 CPU accounting: %w", err)
	}

	return parseCPU(output, start.Add(time.Since(start)/2))
}

// parseCPU requires all CPU accounting fields used by the report.
func parseCPU(output []byte, at time.Time) (cpuSnapshot, error) {
	values := make(map[string]int64)
	for line := range strings.SplitSeq(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}

		value, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || value < 0 {
			return cpuSnapshot{}, errors.New("invalid cgroup CPU counter")
		}

		values[fields[0]] = value
	}
	for _, field := range []string{"usage_usec", "throttled_usec", "nr_throttled"} {
		if _, exists := values[field]; !exists {
			return cpuSnapshot{}, fmt.Errorf("missing cgroup CPU counter %s", field)
		}
	}
	return cpuSnapshot{
		at:        at,
		usage:     values["usage_usec"],
		throttled: values["throttled_usec"],
		periods:   values["nr_throttled"],
	}, nil
}

// cpuDifference measures integrated CPU use over the actual observation interval.
func cpuDifference(before, after cpuSnapshot) (report.CPUUsage, error) {
	result := report.CPUUsage{
		ElapsedSeconds:   after.at.Sub(before.at).Seconds(),
		UsageMicros:      after.usage - before.usage,
		ThrottledMicros:  after.throttled - before.throttled,
		ThrottledPeriods: after.periods - before.periods,
	}
	if result.ElapsedSeconds <= 0 || result.UsageMicros < 0 || result.ThrottledMicros < 0 || result.ThrottledPeriods < 0 {
		return report.CPUUsage{}, errors.New("invalid or reset cgroup CPU counters")
	}
	return result, nil
}
