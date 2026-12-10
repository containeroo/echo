package maintenance

import "time"

const (
	// DefaultInterval schedules database housekeeping once per day.
	DefaultInterval = 24 * time.Hour
	// MinInterval prevents excessive vacuum and pruning work.
	MinInterval = time.Minute
	// MaxRetention bounds operator-configured retention and maintenance durations.
	MaxRetention = 365 * 24 * time.Hour
	// MinRetention prevents accidental immediate removal of operational history.
	MinRetention = time.Hour
)

// Policy configures persisted history retention and maintenance scheduling.
type Policy struct {
	// HistoryRetention bounds retained signal events.
	HistoryRetention time.Duration
	// NotificationRetention bounds terminal delivery records and attempts.
	NotificationRetention time.Duration
	// Interval schedules successful housekeeping runs.
	Interval time.Duration
}

// DefaultPolicy returns the standard maintenance configuration.
func DefaultPolicy() Policy {
	return Policy{
		HistoryRetention:      Retention,
		NotificationRetention: Retention,
		Interval:              DefaultInterval,
	}
}
