package maintenance

import "time"

const (
	// DefaultInterval schedules database housekeeping once per minute.
	DefaultInterval = time.Minute
	// MinInterval bounds the frequency of scheduled pruning passes.
	MinInterval = time.Minute
	// MaxRetention bounds operator-configured retention and maintenance durations.
	MaxRetention = 365 * 24 * time.Hour
	// MinRetention prevents accidental immediate removal of operational history.
	MinRetention = time.Hour
	// DefaultPingHistoryLimit caps ordinary successful ping events per signal.
	DefaultPingHistoryLimit = 1000
	// DefaultEventHistoryLimit caps non-ping events per signal.
	DefaultEventHistoryLimit = 1000
	// DefaultRunHistoryLimit caps completed executions per signal.
	DefaultRunHistoryLimit = 1000
	// DefaultNotificationHistoryLimit caps terminal notifications per signal.
	DefaultNotificationHistoryLimit = 500
	// DefaultPauseHistoryLimit caps closed pauses per signal.
	DefaultPauseHistoryLimit = 100
	// MaxHistoryLimit bounds the work needed to find a signal's retention boundary.
	MaxHistoryLimit = 1000000
)

// Policy configures persisted history retention and maintenance scheduling.
type Policy struct {
	// HistoryRetention bounds retained signal events.
	HistoryRetention time.Duration
	// PingHistoryLimit bounds retained ping events per signal; zero disables the count limit.
	PingHistoryLimit int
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
	// NotificationRetention bounds terminal delivery records and attempts.
	NotificationRetention time.Duration
	// Interval schedules successful housekeeping runs.
	Interval time.Duration
}

// DefaultPolicy returns the standard maintenance configuration.
func DefaultPolicy() Policy {
	return Policy{
		HistoryRetention:         Retention,
		PingHistoryLimit:         DefaultPingHistoryLimit,
		EventHistoryLimit:        DefaultEventHistoryLimit,
		RunHistoryLimit:          DefaultRunHistoryLimit,
		NotificationHistoryLimit: DefaultNotificationHistoryLimit,
		PauseHistoryLimit:        DefaultPauseHistoryLimit,
		NotificationRetention:    Retention,
		Interval:                 DefaultInterval,
	}
}
