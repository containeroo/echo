package maintenance

import "time"

const (
	// SessionInterval bounds the time between expired session sweeps.
	SessionInterval = 15 * time.Minute
	// DefaultMetricHistoryLimit bounds samples per metric.
	DefaultMetricHistoryLimit = 2_000
	// MaxRetention bounds operator-configured retention and maintenance durations.
	MaxRetention = 365 * 24 * time.Hour
	// MinRetention prevents accidental immediate removal of operational history.
	MinRetention = time.Hour
	// DefaultPingHistoryLimit caps ordinary successful ping events per signal.
	DefaultPingHistoryLimit = 2_000
	// DefaultEventHistoryLimit caps non-ping events per signal.
	DefaultEventHistoryLimit = 1_000
	// DefaultRunHistoryLimit caps completed executions per signal.
	DefaultRunHistoryLimit = 1_000
	// DefaultNotificationHistoryLimit caps terminal notifications per signal.
	DefaultNotificationHistoryLimit = 500
	// DefaultPauseHistoryLimit caps closed pauses per signal.
	DefaultPauseHistoryLimit = 100
	// MaxHistoryLimit bounds the work needed to find a signal's retention boundary.
	MaxHistoryLimit = 1_000_000
)

// Policy configures persisted history retention and maintenance scheduling.
type Policy struct {
	// AvailabilityRetention bounds measured uptime independently of detailed history.
	AvailabilityRetention time.Duration
	// PingHistoryLimit bounds retained ping events per signal; zero disables the count limit.
	PingHistoryLimit int
	// PingHistoryExplicit records whether the operator supplied either ping setting.
	PingHistoryExplicit bool
	// PingHistoryRevision orders limit changes across rolling deployments.
	PingHistoryRevision int
	// EventHistoryLimit bounds non-ping events per signal.
	EventHistoryLimit int
	// RunHistoryLimit bounds completed executions per signal.
	RunHistoryLimit int
	// NotificationHistoryLimit bounds terminal notifications per signal.
	NotificationHistoryLimit int
	// PauseHistoryLimit bounds closed pauses per signal.
	PauseHistoryLimit int
	// MetricHistoryLimit bounds samples per metric.
	MetricHistoryLimit int
}

// DefaultPolicy returns the standard maintenance configuration.
func DefaultPolicy() Policy {
	return Policy{
		MetricHistoryLimit:       DefaultMetricHistoryLimit,
		AvailabilityRetention:    Retention,
		PingHistoryLimit:         DefaultPingHistoryLimit,
		EventHistoryLimit:        DefaultEventHistoryLimit,
		RunHistoryLimit:          DefaultRunHistoryLimit,
		NotificationHistoryLimit: DefaultNotificationHistoryLimit,
		PauseHistoryLimit:        DefaultPauseHistoryLimit,
	}
}
