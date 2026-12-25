package frontend

import (
	"net/http"

	"github.com/containeroo/echo/internal/system"
)

// systemData contains the operational snapshot view and shared layout.
type systemData struct {
	layoutData
	// Snapshot contains the presentation of the last completed inspection.
	Snapshot systemSnapshotView
}

// System renders the cached snapshot without initiating collection.
func System(service *system.Service, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		renderSystem(p, w, r, service.Latest())
	}
}

// RefreshSystem collects an explicit snapshot and renders it on the same server.
func RefreshSystem(service *system.Service, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		renderSystem(p, w, r, service.Refresh(r.Context()))
	}
}

// renderSystem prepares the snapshot for the browser without modifying cached data.
func renderSystem(p *Pages, w http.ResponseWriter, r *http.Request, snapshot system.Snapshot) {
	p.render(r, w, http.StatusOK, &systemData{
		Title:    "System",
		Page:     "system",
		User:     currentUser(r).Name,
		Snapshot: newSystemSnapshotView(snapshot),
	})
}
