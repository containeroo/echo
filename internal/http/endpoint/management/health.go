package management

import (
	"context"
	"net/http"
)

// Health returns process liveness without querying storage.
func Health() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// Ready verifies that the configured application roles can serve their duties.
func Ready(check func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if check != nil && check(r.Context()) != nil {
			http.Error(w, "Service unavailable.", http.StatusServiceUnavailable)
			return
		}

		w.WriteHeader(http.StatusNoContent)
	}
}
