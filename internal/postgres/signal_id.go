package postgres

import "github.com/containeroo/echo/internal/signal"

// signalIDParameter converts invalid external IDs to SQL NULL, never a UUID cast error.
func signalIDParameter(id string) any {
	if !signal.IsCanonicalID(id) {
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
