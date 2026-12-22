package maintenance

import "time"

// Storage summarizes the database and Echo's largest history tables.
type Storage struct {
	// Size is the current PostgreSQL database size with units.
	Size string
	// DailyChange is the signed growth per day after a full day of samples.
	DailyChange string
	// Tables reports live row estimates and allocated space including indexes.
	Tables []TableStorage
	// Oldest is populated only by the explicit history scan.
	Oldest *time.Time
	// Scanned distinguishes an empty history from a skipped scan.
	Scanned bool
	// ScanFailed reports a failed or timed-out optional scan.
	ScanFailed bool
}

// TableStorage describes one history category on the administration page.
type TableStorage struct {
	// Name identifies the history category.
	Name string
	// Rows estimates live records since PostgreSQL last refreshed statistics.
	Rows int64
	// Size includes the table, its indexes and out-of-line values.
	Size string
}
