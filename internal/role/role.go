// Package role describes the runtime components selected for an Echo process.
package role

import "slices"

// Name identifies an independently deployable runtime component.
type Name string

const (
	// Server serves the browser UI and REST API.
	Server Name = "server"
	// Ingestion accepts signal reports.
	Ingestion Name = "ingestion"
	// Status serves explicitly published status information.
	Status Name = "status"
	// Scheduler processes monitoring deadlines.
	Scheduler Name = "scheduler"
	// Dispatcher delivers queued notifications.
	Dispatcher Name = "dispatcher"
	// Maintenance performs periodic housekeeping.
	Maintenance Name = "maintenance"
)

// Set preserves the configured order for reporting while providing membership checks.
type Set []Name

// Enabled reports whether this process runs the named component.
func (s Set) Enabled(name Name) bool { return slices.Contains(s, name) }

// Any reports whether at least one of the given roles is enabled.
func (s Set) Any(names ...Name) bool {
	return slices.ContainsFunc(names, s.Enabled)
}

// Only reports whether the named role runs in isolation.
func (s Set) Only(name Name) bool { return len(s) == 1 && s[0] == name }

// Names returns the selected role names for instance metrics.
func (s Set) Names() []string {
	names := make([]string, len(s))
	for i, name := range s {
		names[i] = string(name)
	}
	return names
}
