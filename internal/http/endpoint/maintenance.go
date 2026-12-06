package endpoint

import (
	"errors"
	"net/http"

	"github.com/containeroo/echo/internal/maintenance"
)

// Maintenance renders the database housekeeping status page.
func Maintenance(store maintenance.Store, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		status, err := store.MaintenanceStatus(r.Context())
		if err != nil {
			p.failure(r, w, err, "Unable to load maintenance status.")
			return
		}

		p.render(r, w, http.StatusOK, &maintenanceData{
			Title:       "Maintenance",
			Page:        "maintenance",
			User:        currentUser(r).Name,
			Maintenance: status,
		})
	}
}

// RunMaintenance starts manual housekeeping and redirects to its status page.
func RunMaintenance(store maintenance.Store, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := store.RunMaintenance(r.Context(), true)
		if errors.Is(err, maintenance.ErrBusy) {
			p.Problem(r, w, http.StatusConflict, "Database maintenance is already running.")
			return
		}
		if err != nil {
			p.failure(r, w, err, "Database maintenance failed.")
			return
		}

		p.redirect(w, r, "/maintenance")
	}
}
