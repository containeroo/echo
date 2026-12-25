package frontend

import (
	"context"
	"net/http"
	"net/url"

	"github.com/containeroo/echo/internal/signal"
)

// runtimeBaselineOperations contains the scoped lookup and operational reset.
type runtimeBaselineOperations interface {
	signal.SignalQueries
	ResetRuntimeBaseline(context.Context, string) error
}

// ResetRuntimeBaseline handles an explicitly confirmed browser reset and returns to Executions.
func ResetRuntimeBaseline(repo runtimeBaselineOperations, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parseForm(w, r, maxFormBodySize); err != nil || r.PostForm.Get("confirm") != "yes" {
			finishGroupMutation(p, w, r, signal.ErrInvalid, "")
			return
		}
		window := r.PostForm.Get("runs")
		if _, err := signal.ExecutionWindow(window); err != nil {
			finishGroupMutation(p, w, r, signal.ErrInvalid, "")
			return
		}
		record, err := repo.SignalByPath(r.Context(), r.PathValue("id"))
		if err != nil {
			finishGroupMutation(p, w, r, err, "")
			return
		}
		query := url.Values{"tab": {"executions"}, "runs": {window}}
		destination := scopePath(r) + "/signals/" + record.PathIdentifier() + "?" + query.Encode()
		finishGroupMutation(p, w, r, repo.ResetRuntimeBaseline(r.Context(), record.ID), destination)
	}
}
