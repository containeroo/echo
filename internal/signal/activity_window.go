package signal

import "time"

// ActivityWindow includes the lower boundary and excludes the upper boundary.
type ActivityWindow struct {
	// From is the first included instant.
	From time.Time
	// Until is the first excluded instant.
	Until time.Time
}

// Valid requires a nonempty interval in chronological order.
func (w ActivityWindow) Valid() bool {
	return !w.From.IsZero() && w.From.Before(w.Until)
}

// ValidBucket allows one of thirty bars in a reporting window of up to a year.
func (w ActivityWindow) ValidBucket() bool {
	return w.Valid() && w.Until.Sub(w.From) <= 365*24*time.Hour/30+time.Microsecond
}

// StartText preserves the original database timestamp across navigation.
func (w ActivityWindow) StartText() string { return w.From.UTC().Format(time.RFC3339Nano) }

// EndText preserves the exclusive boundary across navigation.
func (w ActivityWindow) EndText() string { return w.Until.UTC().Format(time.RFC3339Nano) }

// Window returns the entire bucket including any gaps in monitoring.
func (d AvailabilityDay) Window() ActivityWindow { return ActivityWindow{From: d.From, Until: d.Until} }

// ActivityCounts distinguishes missing history from observed zeroes.
type ActivityCounts struct {
	// Pings is unknown when individual successful reports may have been trimmed.
	Pings *int64 `json:"pings"`
	// Failures counts explicit failure reports.
	Failures *int64 `json:"failures"`
	// Deadlines counts schedule breaches, excluding runtime incidents.
	Deadlines *int64 `json:"deadlines"`
}
