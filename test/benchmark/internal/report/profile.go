package report

import "time"

// Profile describes a diagnostic capture from the first ingestion replica during measurement.
type Profile struct {
	// Mode identifies the runtime profile or trace.
	Mode string `json:"mode"`
	// Duration is the requested sampling window (delay before capture for heap).
	Duration time.Duration `json:"duration_ns"`
	// Replica is the one-based ingestion listener index.
	Replica int `json:"replica"`
	// File names the capture relative to the JSON report directory.
	File string `json:"file"`
	// Bytes records the exported artifact size.
	Bytes int64 `json:"bytes"`
	// RequestedAt is the load client's UTC request time.
	RequestedAt time.Time `json:"requested_at"`
	// ReceivedAt is the load client's UTC completion time.
	ReceivedAt time.Time `json:"received_at"`
}
