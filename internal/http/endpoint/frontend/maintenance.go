package frontend

import (
	"net/http"

	"github.com/containeroo/echo/internal/maintenance"
)

// Maintenance renders the database housekeeping status page.
func Maintenance(store maintenance.RequestStore, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		status, err := store.MaintenanceStatus(r.Context())
		if err != nil {
			p.failure(r, w, err, "Unable to load maintenance status.")
			return
		}

		data := &maintenanceData{
			Title:       "Maintenance",
			Page:        "maintenance",
			User:        currentUser(r).Name,
			Maintenance: status,
		}
		storage, err := store.Storage(r.Context(), r.URL.Query().Get("oldest") == "1")
		if err == nil {
			data.Storage = &storage
		}
		p.render(r, w, http.StatusOK, data)
	}
}

// RunMaintenance requests background housekeeping and redirects to its status page.
func RunMaintenance(store maintenance.RequestStore, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := store.RequestMaintenance(r.Context()); err != nil {
			p.failure(r, w, err, "Unable to request database maintenance.")
			return
		}

		p.redirect(w, r, "/maintenance")
	}
}
