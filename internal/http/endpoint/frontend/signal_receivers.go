package frontend

import (
	"net/http"

	"github.com/containeroo/echo/internal/signal"
)

// AssignSignalReceiver attaches one destination by immutable signal ID within the current group.
func AssignSignalReceiver(repo signal.Operations, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parseForm(w, r, maxFormBodySize); err != nil {
			finishGroupMutation(p, w, r, signal.ErrInvalid, "")
			return
		}
		err := repo.AssignSignalReceiver(r.Context(), r.PathValue("id"), r.PostForm.Get("receiver"))
		finishGroupMutation(p, w, r, err, scopePath(r)+"/signals")
	}
}
