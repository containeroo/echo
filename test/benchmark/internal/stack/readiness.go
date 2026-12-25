package stack

import (
	"context"
	"github.com/containeroo/echo/test/internal/docker"
	"os/exec"
	"strings"
	"time"
)

const (
	// startupTimeout bounds readiness probes.
	startupTimeout = 60 * time.Second
)

// waitURL retries a bounded HTTP probe, retaining the existing curl-based mock boundary.
func waitURL(ctx context.Context, url string, accept func(string) bool) error {
	ctx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()

	return docker.Wait(ctx, time.Second, func(ctx context.Context) bool {
		data, err := exec.CommandContext(ctx, "curl", "--fail", "--silent", "--max-time", "2", url).Output()
		return err == nil && (accept == nil || accept(string(data)))
	})
}

// WaitLeader requires an elected scheduler before admitting measured work.
func (h *Stack) WaitLeader(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()

	return docker.Wait(ctx, time.Second, func(ctx context.Context) bool {
		for _, url := range h.allMetrics {
			data, err := exec.CommandContext(ctx, "curl", "--fail", "--silent", "--max-time", "5", url).Output()
			if err == nil && hasLeader(string(data)) {
				return true
			}
		}
		return false
	})
}

// hasLeader checks the exact Prometheus sample, not an arbitrary substring.
func hasLeader(body string) bool {
	for line := range strings.SplitSeq(body, "\n") {
		if line == "echo_worker_leader 1" {
			return true
		}
	}

	return false
}
