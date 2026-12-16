package endpoint

import (
	"net/http"

	"github.com/containeroo/echo/internal/system"
)

// systemData contains the cached operational snapshot and shared layout.
type systemData struct {
	layoutData
	// Snapshot contains the last completed inspection.
	Snapshot system.Snapshot
}

// System renders the cached snapshot without initiating collection.
func System(service *system.Service, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p.render(r, w, http.StatusOK, &systemData{
			Title:    "System",
			Page:     "system",
			User:     currentUser(r).Name,
			Snapshot: service.Latest(),
		})
	}
}

// RefreshSystem collects an explicit snapshot and renders it on the same server.
func RefreshSystem(service *system.Service, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		snapshot := service.Refresh(r.Context())
		p.render(r, w, http.StatusOK, &systemData{
			Title:    "System",
			Page:     "system",
			User:     currentUser(r).Name,
			Snapshot: snapshot,
		})
	}
}
