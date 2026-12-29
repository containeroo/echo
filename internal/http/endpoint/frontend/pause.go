package frontend

import (
	"net/http"
	"time"

	"github.com/containeroo/echo/internal/signal"
)

// pauseOperations contains only the reads and writes used by monitoring controls.
type pauseOperations interface {
	signal.SignalQueries
	signal.PauseControls
}

// PauseSignal suspends monitoring using an authorized browser form submission.
func PauseSignal(repo pauseOperations, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parseForm(w, r, maxFormBodySize); err != nil {
			finishGroupMutation(p, w, r, signal.ErrInvalid, "")
			return
		}
		request, err := pauseFromForm(r.PostForm.Get("pause"))
		if err != nil {
			finishGroupMutation(p, w, r, err, "")
			return
		}
		changeSignalPause(w, r, repo, p, func(id string) error {
			return repo.PauseSignal(r.Context(), id, request)
		})
	}
}

// ResumeSignal restarts an authorized signal through its browser route.
func ResumeSignal(repo pauseOperations, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		changeSignalPause(w, r, repo, p, func(id string) error {
			return repo.ResumeSignal(r.Context(), id)
		})
	}
}

// changeSignalPause resolves the browser identifier before mutating the immutable ID.
func changeSignalPause(w http.ResponseWriter, r *http.Request, repo signal.SignalQueries, p *Pages, change func(string) error) {
	record, err := repo.SignalByPath(r.Context(), r.PathValue("id"))
	if err != nil {
		finishGroupMutation(p, w, r, err, "")
		return
	}
	// A selected row can outlive a move or a slug reassignment.
	if expected := r.Header.Get("X-Echo-Signal-ID"); expected != "" && expected != record.ID {
		finishGroupMutation(p, w, r, signal.ErrUnknown, "")
		return
	}

	err = change(record.ID)
	finishGroupMutation(p, w, r, err, scopePath(r)+"/signals/"+record.PathIdentifier())
}

// pauseFromForm accepts the two indefinite modes or a bounded Go duration.
func pauseFromForm(value string) (signal.PauseRequest, error) {
	request := signal.PauseRequest{Mode: signal.PauseMode(value)}
	if request.Mode == signal.PauseManual || request.Mode == signal.PauseUntilPing {
		return request, request.Validate()
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return signal.PauseRequest{}, signal.ErrInvalid
	}
	request = signal.PauseRequest{Mode: signal.PauseTimed, Duration: duration}
	return request, request.Validate()
}
