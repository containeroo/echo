package load

import (
	"context"
	"fmt"
	"io"
	"net/http/httptrace"
	"runtime"
	"sync/atomic"
	"time"
)

// ClientStats describes the actual process generating traffic, not the coordinator.
type ClientStats struct {
	// Platform identifies the load worker operating system and architecture.
	Platform string `json:"platform"`
	// GOMAXPROCS records the effective Go scheduler parallelism.
	GOMAXPROCS int `json:"gomaxprocs"`
	// CPUSeconds is process user plus system CPU during the phase, including drain.
	CPUSeconds *float64 `json:"cpu_seconds,omitempty"`
	// PeakRSSBytes is the process lifetime RSS high-water mark at phase end, including warmup.
	PeakRSSBytes *int64 `json:"peak_rss_bytes,omitempty"`
	// FileLimit is the effective soft descriptor limit when supported.
	FileLimit *uint64 `json:"file_limit,omitempty"`
	// NewConnections counts non-reused HTTP connection acquisitions.
	NewConnections int64 `json:"new_connections"`
	// ReusedConnections counts reused HTTP connection acquisitions.
	ReusedConnections int64 `json:"reused_connections"`
	// DialAttempts counts transport connection attempts, including unsuccessful attempts.
	DialAttempts int64 `json:"dial_attempts"`
}

// connectionCounts accumulates transport observations across workers and callbacks.
type connectionCounts struct {
	// fresh counts first use of a connection.
	fresh atomic.Int64
	// reused counts acquisitions of previously used connections.
	reused atomic.Int64
	// dials counts attempted connections.
	dials atomic.Int64
}

// trace installs one phase-scoped HTTP trace instead of allocating one per ping.
func (c *connectionCounts) trace(ctx context.Context) context.Context {
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			if info.Reused {
				c.reused.Add(1)
				return
			}
			c.fresh.Add(1)
		},
		ConnectStart: func(_, _ string) { c.dials.Add(1) },
	})
}

// clientStats reports phase CPU and lifetime RSS with explicitly optional OS statistics.
func (c *connectionCounts) clientStats(before processUsage) *ClientStats {
	after := readProcessUsage()
	result := &ClientStats{
		Platform:          runtime.GOOS + "/" + runtime.GOARCH,
		GOMAXPROCS:        runtime.GOMAXPROCS(0),
		PeakRSSBytes:      after.rss,
		FileLimit:         after.fileLimit,
		NewConnections:    c.fresh.Load(),
		ReusedConnections: c.reused.Load(),
		DialAttempts:      c.dials.Load(),
	}
	if before.cpu != nil && after.cpu != nil && *after.cpu >= *before.cpu {
		seconds := *after.cpu - *before.cpu
		result.CPUSeconds = &seconds
	}
	return result
}

// processUsage holds OS-specific cumulative process observations.
type processUsage struct {
	// cpu is cumulative user and system CPU seconds.
	cpu *float64
	// rss is the lifetime resident-memory high-water mark in bytes.
	rss *int64
	// fileLimit is the effective soft descriptor limit.
	fileLimit *uint64
}

// Print describes the measured load process and connection behaviour.
func (s *ClientStats) Print(output io.Writer, elapsed time.Duration) {
	if s == nil {
		return
	}
	_, _ = fmt.Fprintf(output, "Load client: %s, GOMAXPROCS=%d, HTTP new/reused acquisitions=%d/%d, dial attempts=%d\n", s.Platform, s.GOMAXPROCS, s.NewConnections, s.ReusedConnections, s.DialAttempts)
	if s.CPUSeconds != nil && elapsed > 0 {
		_, _ = fmt.Fprintf(output, "Load client CPU: %.1f%% (%.3fs CPU)\n", *s.CPUSeconds/elapsed.Seconds()*100, *s.CPUSeconds)
	}
	if s.PeakRSSBytes != nil {
		_, _ = fmt.Fprintf(output, "Load client lifetime peak RSS: %.1f MiB\n", float64(*s.PeakRSSBytes)/(1024*1024))
	}
	if s.FileLimit != nil {
		_, _ = fmt.Fprintf(output, "Load client effective soft FD limit: %d\n", *s.FileLimit)
	}
}
