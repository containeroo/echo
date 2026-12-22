package group

import "errors"

// ErrQuota indicates that a group has reached the configured resource limit.
var ErrQuota = errors.New("group resource quota reached")

// Quotas sets per-group resource ceilings. Zero disables the corresponding ceiling.
type Quotas struct {
	// Signals bounds monitoring jobs.
	Signals int
	// Receivers bounds group-owned notification endpoints.
	Receivers int
	// Secrets bounds group-owned credentials.
	Secrets int
}
