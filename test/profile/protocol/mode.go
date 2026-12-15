// Package protocol defines the shared runtime profiling modes and limits.
package protocol

import "time"

// Mode selects a single runtime profile to avoid mixing sampling overheads.
type Mode string

const (
	// ModeCPU samples executing goroutines.
	ModeCPU Mode = "cpu"
	// ModeAllocs samples allocation deltas during the requested window.
	ModeAllocs Mode = "allocs"
	// ModeHeap snapshots sampled live memory without forcing garbage collection.
	ModeHeap Mode = "heap"
	// ModeMutex samples contended mutex holders.
	ModeMutex Mode = "mutex"
	// ModeBlock samples synchronization blocking.
	ModeBlock Mode = "block"
	// ModeTrace records runtime execution events.
	ModeTrace Mode = "trace"
)

// DurationLimit returns the maximum sampling duration for the selected mode.
func (m Mode) DurationLimit() time.Duration {
	if m == ModeTrace {
		return MaxTraceDuration
	}

	return MaxDuration
}

// ValidDuration checks the whole-second sampling bounds supported by pprof.
func (m Mode) ValidDuration(duration time.Duration) bool {
	return duration >= time.Second &&
		duration <= m.DurationLimit() &&
		duration%time.Second == 0
}

const (
	// Port is the isolated fixture profiling listener port.
	Port = 6060
	// DefaultDuration is the default sampling window.
	DefaultDuration = 20 * time.Second
	// MaxDuration bounds timed profiles and heap sampling delays.
	MaxDuration = time.Minute
	// MaxTraceDuration bounds the more expensive execution trace.
	MaxTraceDuration = 10 * time.Second
	// StartDelay lets measured HTTP workers begin before sampling.
	StartDelay = time.Second
	// EndMargin reserves time for exporting the profile before admission ends.
	EndMargin = time.Second
	// MutexFraction samples one in five contention events on average.
	MutexFraction = 5
	// BlockRate samples approximately one blocking event per millisecond blocked.
	BlockRate = int(time.Millisecond)
)

// Valid reports whether a supported profile was explicitly selected.
func (m Mode) Valid() bool {
	switch m {
	case ModeCPU, ModeAllocs, ModeHeap, ModeMutex, ModeBlock, ModeTrace:
		return true
	default:
		return false
	}
}

// Extension distinguishes execution traces from compressed pprof data.
func (m Mode) Extension() string {
	if m == ModeTrace {
		return ".trace"
	}
	return ".pprof"
}
