package postgres

import "github.com/containeroo/echo/internal/ascii"

// isSignalID accepts only the canonical lowercase UUID spelling used by public signal IDs.
func isSignalID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i := range len(id) {
		switch i {
		case 8, 13, 18, 23:
			if id[i] != '-' {
				return false
			}
		default:
			if !ascii.IsLowerHexDigit(id[i]) {
				return false
			}
		}
	}
	return true
}

// signalIDParameter converts invalid external IDs to SQL NULL, never a UUID cast error.
func signalIDParameter(id string) any {
	if !isSignalID(id) {
		return nil
	}
	return id
}

// signalLookup selects the indexed browser slug or canonical UUID predicate.
func signalLookup(id string, browser bool) (string, any) {
	if browser {
		return "\nAND m.slug = $3\n", id
	}
	return "\nAND m.id = $3::text::uuid\n", signalIDParameter(id)
}
