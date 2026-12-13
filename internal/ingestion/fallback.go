package ingestion

// FallbackReason identifies why an admitted ping needed synchronous processing.
type FallbackReason uint8

const (
	// FallbackTargetUnavailable indicates a skipped lock or an unresolved address.
	FallbackTargetUnavailable FallbackReason = iota
	// FallbackDuplicateTarget retains the former duplicate fallback label for benchmark comparisons.
	FallbackDuplicateTarget
	// FallbackExecution indicates execution correlation or a retained expiry boundary.
	FallbackExecution
	// FallbackLifecycle indicates a pause, outage or overdue monitoring deadline.
	FallbackLifecycle
	// FallbackAmbiguousAddress indicates an inconsistent address mapping.
	FallbackAmbiguousAddress
	// FallbackRollback indicates a confirmed rollback followed by individual retries.
	FallbackRollback
	// FallbackReasonCount bounds the fixed set of diagnostic reasons.
	FallbackReasonCount
)

// String returns the stable metric label for a fallback reason.
func (r FallbackReason) String() string {
	return [...]string{
		"target_unavailable",
		"duplicate_target",
		"execution",
		"lifecycle",
		"ambiguous_address",
		"rollback",
	}[r]
}

// FallbackCounts records mutually exclusive reasons without per-batch map allocation.
type FallbackCounts [FallbackReasonCount]int

// Total returns the number of requests routed to synchronous processing.
func (c FallbackCounts) Total() int {
	var total int
	for _, count := range c {
		total += count
	}
	return total
}
