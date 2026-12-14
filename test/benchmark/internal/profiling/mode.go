// Package profiling provides the private, benchmark-only Go runtime profiler.
package profiling

import "time"

// Mode selects a single runtime profile to avoid mixing sampling overheads.
type Mode string

const (
	// CPU samples executing goroutines.
	CPU Mode = "cpu"
	// Allocs samples allocation deltas during the requested window.
	Allocs Mode = "allocs"
	// Heap snapshots sampled live memory without forcing garbage collection.
	Heap Mode = "heap"
	// Mutex samples contended mutex holders.
	Mutex Mode = "mutex"
	// Block samples synchronization blocking.
	Block Mode = "block"
	// Trace records runtime execution events.
	Trace Mode = "trace"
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
	case CPU, Allocs, Heap, Mutex, Block, Trace:
		return true
	default:
		return false
	}
}

// ValidDuration checks the whole-second sampling bounds supported by pprof.
func (m Mode) ValidDuration(duration time.Duration) bool {
	if duration < time.Second || duration > MaxDuration || duration%time.Second != 0 {
		return false
	}
	return m != Trace || duration <= MaxTraceDuration
}

// Extension distinguishes execution traces from compressed pprof data.
func (m Mode) Extension() string {
	if m == Trace {
		return ".trace"
	}
	return ".pprof"
}
