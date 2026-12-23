package signal

// ReceiverKind selects a notification delivery adapter.
type ReceiverKind string

const (
	// ReceiverWebhook selects HTTP webhook delivery.
	ReceiverWebhook ReceiverKind = "webhook"
	// ReceiverEmail selects SMTP email delivery.
	ReceiverEmail ReceiverKind = "email"
)

// Valid reports whether the receiver kind identifies a supported adapter.
func (k ReceiverKind) Valid() bool { return k == ReceiverWebhook || k == ReceiverEmail }

// EventKind identifies an activity in signal history.
type EventKind string

const (
	// EventStarted records the beginning of monitoring.
	EventStarted EventKind = "started"
	// EventFailure records an explicit failure report.
	EventFailure EventKind = "failure"
	// EventPing records a successful report.
	EventPing EventKind = "ping"
	// EventMissing records a transition to missing.
	EventMissing EventKind = "missing"
	// EventMetricFailed marks a confirmed metric violation.
	EventMetricFailed EventKind = "metric_failed"
	// EventMetricRecovered marks the first passing sample after a confirmed violation.
	EventMetricRecovered EventKind = "metric_recovered"
	// EventRuntimeWarning records a slow execution without changing signal health.
	EventRuntimeWarning EventKind = "runtime_warning"
	// EventRuntimeDegraded records a consecutive completed-runtime anomaly warning.
	EventRuntimeDegraded EventKind = "runtime_degraded"
	// EventRuntimeRecovered records a return to the configured runtime range.
	EventRuntimeRecovered EventKind = "runtime_recovered"
	// EventRuntimeBaselineReset records an operator starting a new learning period.
	EventRuntimeBaselineReset EventKind = "runtime_baseline_reset"
	// EventRestored records a transition out of missing.
	EventRestored EventKind = "restored"
	// EventPaused records suspension without a restoration notification.
	EventPaused EventKind = "paused"
	// EventResumed records the restart of monitoring.
	EventResumed EventKind = "resumed"
	// EventNotification identifies a projected delivery entry in operational history, not a persisted signal event.
	EventNotification EventKind = "notification"
)

// Notifies reports whether the event can trigger or simulate a notification.
func (k EventKind) Notifies() bool {
	switch k {
	case EventMissing, EventRestored,
		EventRuntimeWarning, EventRuntimeDegraded, EventRuntimeRecovered,
		EventMetricFailed, EventMetricRecovered:
		return true
	}

	return false
}

// ReportKind identifies an accepted incoming signal report.
type ReportKind string

const (
	// ReportStart identifies an execution start request.
	ReportStart ReportKind = "start"
	// ReportHeartbeat identifies an accepted execution liveness report.
	ReportHeartbeat ReportKind = "heartbeat"
	// ReportProgress identifies an accepted explicit progress report.
	ReportProgress ReportKind = "progress"
	// ReportPing identifies a successful ping request.
	ReportPing ReportKind = "ping"
	// ReportFailure identifies an explicit failure request.
	ReportFailure ReportKind = "fail"
)

// Valid reports whether the report kind belongs to the bounded metrics vocabulary.
func (k ReportKind) Valid() bool {
	return k == ReportPing || k == ReportFailure || k == ReportStart || k == ReportHeartbeat || k == ReportProgress
}

// DeliveryStatus describes a durable notification delivery or completed attempt outcome.
type DeliveryStatus string

const (
	// DeliveryPending identifies queued work that has not yet been attempted.
	DeliveryPending DeliveryStatus = "pending"
	// DeliveryRetrying identifies failed work scheduled for another attempt.
	DeliveryRetrying DeliveryStatus = "retrying"
	// DeliveryDelivered identifies an accepted notification.
	DeliveryDelivered DeliveryStatus = "delivered"
	// DeliveryExhausted identifies work that used its retry budget.
	DeliveryExhausted DeliveryStatus = "exhausted"
	// DeliveryCancelled identifies work removed from the queue before completion.
	DeliveryCancelled DeliveryStatus = "cancelled"
)

// HistoryFilter selects the event categories included in a timeline query.
type HistoryFilter string

const (
	// HistorySignificant excludes ordinary successful reports.
	HistorySignificant HistoryFilter = "significant"
	// HistoryAll includes all activity.
	HistoryAll HistoryFilter = "all"
	// HistoryPings includes successful reports only.
	HistoryPings HistoryFilter = "ping"
	// HistoryLifecycle includes lifecycle changes and failures.
	HistoryLifecycle HistoryFilter = "lifecycle"
	// HistoryNotifications includes notification delivery records.
	HistoryNotifications HistoryFilter = "notification"
)

// Valid reports whether the history filter is supported.
func (k HistoryFilter) Valid() bool {
	switch k {
	case HistorySignificant, HistoryAll, HistoryPings, HistoryLifecycle, HistoryNotifications:
		return true
	default:
		return false
	}
}
