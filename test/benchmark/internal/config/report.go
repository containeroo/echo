package config

// ReportMode selects the console detail independently of JSON collection.
type ReportMode string

const (
	// ReportAuto honors the legacy summary flag.
	ReportAuto ReportMode = "auto"
	// ReportCompact prints essential results.
	ReportCompact ReportMode = "compact"
	// ReportDetailed prints formatted SQL statistics as well as essential results.
	ReportDetailed ReportMode = "detailed"
	// ReportDebug includes infrastructure and raw diagnostic output.
	ReportDebug ReportMode = "debug"
)

// EffectiveReport preserves the legacy summary flag when no explicit mode is supplied.
func EffectiveReport(mode ReportMode, summary bool) ReportMode {
	if mode != "" && mode != ReportAuto {
		return mode
	}

	if summary {
		return ReportCompact
	}

	return ReportDetailed
}

// DefaultSQLWidth is the default SQL snippet length.
const DefaultSQLWidth = 100

// MaxSQLWidth bounds console SQL snippets.
const MaxSQLWidth = 1000

// DebugOutput reports whether raw diagnostic output is enabled.
func (c Config) DebugOutput() bool {
	return EffectiveReport(c.Report, c.Summary) == ReportDebug
}
