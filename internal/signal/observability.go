package signal

// OperationalSnapshot describes persisted monitoring and delivery state at one database snapshot.
type OperationalSnapshot struct {
	// Signals counts all persisted signals.
	Signals int64
	// Alerting counts signals in the persisted alerting state.
	Alerting int64
	// Pending counts all queue entries, including leased and retrying deliveries.
	Pending int64
	// Inflight counts queue entries with an unexpired lease.
	Inflight int64
	// ExpiredLeases counts queue entries whose lease expired without acknowledgement.
	ExpiredLeases int64
	// QueueAgeSeconds measures the age of the oldest pending delivery's original admission.
	QueueAgeSeconds float64
	// SchedulerLagSeconds measures how long the earliest unprocessed deadline has been overdue.
	SchedulerLagSeconds float64
	// Delivered counts retained deliveries currently marked delivered.
	Delivered int64
	// Exhausted counts retained deliveries currently marked exhausted.
	Exhausted int64
	// Cancelled counts retained deliveries currently marked cancelled.
	Cancelled int64
}
