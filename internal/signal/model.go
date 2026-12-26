package signal

import (
	"errors"
	"time"
)

// ErrRateLimited indicates the signal or group exhausted its report allowance.
var ErrRateLimited = errors.New("report rate limit exceeded")

// ErrUnauthorized indicates that a ping lacks its required credential.
var ErrUnauthorized = errors.New("invalid ping token")

// ErrUnknown indicates a ping was submitted for an unknown signal.
var ErrUnknown = errors.New("unknown signal")

// RuntimeState summarizes running and completed executions at the last observation.
type RuntimeState struct {
	// RunningCount counts currently unfinished executions.
	RunningCount int64 `json:"-"`
	// RunningSince is the oldest unfinished execution start.
	RunningSince *time.Time `json:"-"`
	// LastRuntime is the last measured terminal execution duration, when known.
	LastRuntime *time.Duration `json:"-"`
	// SlowCount counts running executions past their warning threshold.
	SlowCount int64 `json:"-"`
	// RuntimeDegraded reports the persisted performance warning independently of health.
	RuntimeDegraded bool `json:"-"`
}

// Health describes availability and suspension at a single observation time.
type Health struct {
	// ObservedAt is the timestamp of the status snapshot.
	ObservedAt time.Time `json:"-"`
	// LastPing records the most recent successfully received ping.
	LastPing *time.Time
	// NextExpected is the next expected ping timestamp, if monitoring has started.
	NextExpected *time.Time
	// Status reflects recorded missing transitions and the current signal deadline.
	Status Status
	// FailureReason describes the latest unresolved failure.
	FailureReason string `json:"-"`
	// Late indicates an expected ping has not arrived but its grace period remains.
	Late bool `json:"-"`
	// PauseMode describes the active suspension, if any.
	PauseMode PauseMode `json:"-"`
	// PauseUntil is the automatic resumption deadline for a timed suspension.
	PauseUntil *time.Time `json:"-"`
}

// Settings contains signal configuration shared by submitted changes and query results.
type Settings struct {
	// PingAlias is an optional globally unique, readable alternative to the permanent ID.
	PingAlias string
	// Title is the administrator-facing signal label.
	Title string
	// Description provides optional context for the signal.
	Description string
	// Labels contains case-sensitive classification metadata.
	Labels Labels
	// Schedule sets the expected ping cadence and grace period.
	Schedule
	// Limits sets the optional execution deadlines.
	Limits ExecutionLimits
	// Metrics lists the measurements accepted on completed reports.
	Metrics []Metric
	// Degradation configures optional completed-runtime anomaly detection.
	Degradation DegradationPolicy
	// FailureMessages enables retention of short diagnostics submitted with failed reports.
	FailureMessages bool
	// SuccessSummaries enables retention of summaries submitted with successful completion reports.
	SuccessSummaries bool
	// Secure reports whether incoming pings require a token.
	Secure bool
	// Receivers lists assigned notification receiver IDs.
	Receivers []string
}

// SaveRequest creates or replaces a signal without accepting observed state or access flags.
type SaveRequest struct {
	// ID selects the signal to replace. An empty ID creates a signal.
	ID string
	// Settings contains the desired configuration.
	Settings
	// AutoPingAlias requests an automatically allocated alias on browser creation.
	AutoPingAlias bool `json:"-"`
	// StartImmediately arms the signal before its first ping.
	StartImmediately bool
	// PingTokenHash supplies a new token digest on save; nil preserves an existing secured token.
	PingTokenHash []byte `json:"-"`
	// DisabledReceivers identifies assigned destinations to mute on replacement.
	DisabledReceivers []string
}

// Record describes a configured signal and its latest health state.
type Record struct {
	// Settings holds the persisted configuration.
	Settings
	// Health reflects the last evaluation of the signal schedule.
	Health
	// RuntimeState tracks execution performance independently of availability.
	RuntimeState
	// GroupID owns the signal independently of its immutable ping slug.
	GroupID string
	// GroupName displays the current owning group.
	GroupName string
	// CanEdit indicates whether the current actor may modify the signal.
	CanEdit bool
	// Managed reports whether deployment YAML owns resource configuration.
	Managed bool
	// ID is the stable identifier used by ping URLs and persistence.
	ID string
	// Slug is the stable group-local browser identifier.
	Slug string `json:"-"`
	// ReceiverBadges contains the safe display metadata for assigned destinations.
	ReceiverBadges []ReceiverBadge `json:"-"`
	// DisabledReceivers lists assigned destinations muted for this signal only.
	DisabledReceivers []string
}

// PingPath returns the preferred ping path without changing the permanent identifier.
func (m Record) PingPath() string {
	return m.Settings.PingPath(m.ID)
}

// PingPath selects the configured alias or the assigned signal ID.
func (m Settings) PingPath(id string) string {
	if m.PingAlias != "" {
		return "/ping/" + m.PingAlias
	}
	return "/ping/" + id
}

// ReceiverMetadata contains only receiver information safe for authorized listing.
type ReceiverMetadata struct {
	// GroupID is empty for an instance-owned global receiver.
	GroupID string
	// Name is the display label of the receiver.
	Name string
	// Description explains the destination without exposing its settings.
	Description string
	// CanEdit indicates whether the current actor may access receiver settings.
	CanEdit bool
	// Managed reports whether deployment YAML owns resource configuration.
	Managed bool
	// ID is the unique identifier of the notification receiver.
	ID string
	// Slug is the stable scope-local browser identifier.
	Slug string `json:"-"`
	// Kind selects the webhook or email delivery adapter.
	Kind ReceiverKind
	// Icon is a catalog identifier or custom; empty uses the receiver kind.
	Icon string
	// SkipMissing suppresses missing, runtime warning and degradation notifications.
	SkipMissing bool
	// SkipRestored suppresses health restoration and runtime recovery notifications.
	SkipRestored bool
}

// Receiver identifies a notification destination and its configuration.
type Receiver struct {
	// GroupID is empty for an instance-owned global receiver.
	GroupID string
	// Name is the display label of the receiver.
	Name string
	// Description explains the destination without exposing its settings.
	Description string
	// CanEdit indicates whether the current actor may access receiver settings.
	CanEdit bool
	// Managed reports whether deployment YAML owns resource configuration.
	Managed bool
	// ID is the unique identifier of the notification receiver.
	ID string
	// Slug is the stable scope-local browser identifier.
	Slug string `json:"-"`
	// Kind selects the webhook or email delivery adapter.
	Kind ReceiverKind
	// Icon is a catalog identifier or custom; empty uses the receiver kind.
	Icon string
	// IconData carries uploaded image bytes on writes only.
	IconData []byte `json:"-"`
	// SkipMissing suppresses missing, runtime warning and degradation notifications.
	SkipMissing bool
	// SkipRestored suppresses health restoration and runtime recovery notifications.
	SkipRestored bool
	// KeepSigningKey preserves the persisted webhook key during an explicit edit.
	KeepSigningKey bool `json:"-"`
	// Settings contains the receiver's encrypted-at-rest delivery parameters.
	Settings ReceiverSettings
}

// Event describes a signal transition dispatched to notification receivers.
type Event struct {
	// GroupName identifies the current owning group for notification templates and history.
	GroupName string `db:"-"`

	// Title is a display label enriched from the signal during delivery.
	Title string `db:"-" json:"-"`
	// Description contains the current signal description at delivery time.
	Description string `db:"-" json:"-"`
	// Labels contains the current signal labels at delivery time.
	Labels Labels `db:"-" json:"-"`
	// GroupID identifies the current owning group for the signal overview URL.
	GroupID string `db:"-" json:"-"`
	// SignalURL links to the authenticated signal overview, never the ping endpoint.
	SignalURL string `db:"-" json:"-"`
	// Reason describes the recorded lifecycle transition.
	Reason string `db:"-" json:"-"`
	// FailureMessage is the optional diagnostic attached to this event at report time.
	FailureMessage string `db:"-" json:"-"`
	// ExecutionSummary is the optional summary snapshotted with a successful completion.
	ExecutionSummary string `db:"-" json:"-"`
	// OutageStart records when the restored outage began, if known.
	OutageStart *time.Time `db:"-" json:"-"`
	// Downtime is the duration of a restored outage; OutageStart indicates coverage.
	Downtime time.Duration `db:"-" json:"-"`
	// Cron is the five-field expression when the signal uses a cron schedule.
	Cron string `db:"-" json:"-"`
	// Timezone identifies the cron schedule's IANA timezone.
	Timezone string `db:"-" json:"-"`
	// GracePeriod extends the expected ping deadline before alerting.
	GracePeriod time.Duration `db:"-" json:"-"`
	// LastPing is the last successful ping at the event, if known.
	LastPing *time.Time `db:"-" json:"-"`
	// NextExpected is the scheduled ping deadline at the event, if known.
	NextExpected *time.Time `db:"-" json:"-"`
	// LateAfter is the configured expected ping interval.
	LateAfter time.Duration `db:"-" json:"-"`
	// Since is the elapsed time since the preceding successful ping.
	Since time.Duration `db:"-" json:"-"`
	// DeliveryID is a stable idempotency token for an individual receiver delivery.
	DeliveryID string `db:"-" json:"-"`
	// SignalID identifies the signal that produced the event.
	SignalID string
	// Test marks a transient simulated lifecycle event.
	Test bool `db:"-" json:"-"`
	// Kind identifies the recorded event.
	Kind EventKind
	// At is the timestamp when the signal event occurred.
	At time.Time
}

// ReceiverSettings contains the delivery parameters saved by the administrator.
type ReceiverSettings struct {
	// URL is the destination of webhook deliveries.
	URL string `yaml:"url"`
	// Method selects the webhook HTTP method; empty defaults to POST.
	Method string `yaml:"method"`
	// SigningKey authenticates outgoing webhooks when nonempty and is encrypted at rest.
	SigningKey string `yaml:"signing-key"`
	// Headers contains additional HTTP request headers for webhooks.
	Headers map[string]string `yaml:"headers"`
	// Host is the hostname of the SMTP server.
	Host string `yaml:"host"`
	// Port is the TCP port of the SMTP server.
	Port int `yaml:"port"`
	// User is the SMTP authentication username.
	User string `yaml:"user"`
	// Password is the SMTP authentication secret.
	Password string `yaml:"password"`
	// From is the sender address for email notifications.
	From string `yaml:"from"`
	// To lists recipients of email notifications.
	To []string `yaml:"to"`
	// TLS selects the SMTP transport security mode.
	TLS string `yaml:"tls"`
	// Title is the optional notification title or email subject template.
	Title string `yaml:"title"`
	// Vars holds receiver-specific template variables, including unresolved secret references.
	Vars map[string]string `yaml:"vars"`
	// Preset identifies the copied preset for editor metadata only.
	Preset string `yaml:"preset"`
	// PresetMetadata preserves the copied editor schema after catalog changes.
	PresetMetadata *PresetMetadata `yaml:"preset-metadata"`
	// Response defines optional webhook response acceptance criteria.
	Response ResponseRule `yaml:"response"`
	// Body is the optional notification payload template.
	Body string `yaml:"body"`
}

// Label returns the human-readable description of the recorded event.
func (e Event) Label() string {
	switch e.Kind {
	case EventStarted:
		return "Monitoring started"
	case EventFailure:
		return "Failure reported"
	case EventPing:
		return "Ping received"
	case EventMissing:
		return "Missing"
	case EventMetricFailed:
		return "Metric condition failed"
	case EventMetricRecovered:
		return "Metric condition recovered"
	case EventRuntimeWarning:
		return "Slow execution"
	case EventRuntimeDegraded:
		return "Runtime degraded"
	case EventRuntimeRecovered:
		return "Runtime recovered"
	case EventRuntimeBaselineReset:
		return "Runtime baseline reset"
	case EventRestored:
		return "Signal restored"
	case EventPaused:
		return "Monitoring paused"
	case EventResumed:
		return "Monitoring resumed"
	default:
		return string(e.Kind)
	}
}
