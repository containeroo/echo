package endpoint

import (
	"bytes"
	"context"
	"errors"
	"net/http"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
)

// moveDestinations returns only other groups the actor is allowed to manage.
func moveDestinations(groups []group.Group, source string) []group.Group {
	var destinations []group.Group
	for _, candidate := range groups {
		if candidate.ID != source && candidate.Role.Allows(group.Manager) {
			destinations = append(destinations, candidate)
		}
	}
	return destinations
}

// MoveSignal performs the authorized atomic signal transfer from the editor modal.
func MoveSignal(repo signal.SignalMutations, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parseForm(w, r, maxFormBodySize); err != nil {
			p.formProblem(r, w, http.StatusBadRequest, "Invalid transfer form.", nil)
			return
		}
		scope := group.FromContext(r.Context())
		destination := r.PostForm.Get("destination")

		err := repo.MoveSignal(r.Context(), scope.Actor, scope.GroupID, destination, r.PostForm.Get("id"), r.PostForm["receiver"])

		finishGroupMutation(p, w, r, err, "/groups/"+destination+"/signals")
	}
}

// MoveSignalReceivers serves the authorized destination's receiver choices as an HTML fragment.
func MoveSignalReceivers(groups group.Repository, signals signal.ReceiverQueries, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scope := group.FromContext(r.Context())
		destination := r.URL.Query().Get("destination")

		receivers, err := moveReceiverChoices(r.Context(), groups, signals, scope, destination)
		if err != nil {
			finishGroupMutation(p, w, r, err, "")
			return
		}

		var body bytes.Buffer
		data := signalFormData{
			Prefix:    p.prefix,
			Receivers: receivers,
			ForMove:   true,
		}

		if err := p.templates["dashboard"].ExecuteTemplate(&body, "move-receiver-choices", data); err != nil {
			p.failure(r, w, err, "Unable to load destination receivers.")
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Echo-Fragment", "move-receiver-choices")
		_, _ = w.Write(body.Bytes())
	}
}

// moveReceiverChoices checks destination manager access before loading group-owned receiver metadata.
func moveReceiverChoices(ctx context.Context, groups group.Repository, signals signal.ReceiverQueries, scope group.Scope, destination string) ([]signal.ReceiverMetadata, error) {
	if destination == scope.GroupID {
		return nil, group.ErrForbidden
	}

	target, err := groups.Group(ctx, scope.Actor, destination)
	if errors.Is(err, group.ErrNotFound) {
		return nil, group.ErrForbidden
	}
	if err != nil {
		return nil, err
	}
	if !target.Role.Allows(group.Manager) {
		return nil, group.ErrForbidden
	}

	ctx = group.WithScope(ctx, group.Scope{Actor: scope.Actor, GroupID: destination})
	receivers, err := signals.Receivers(ctx)
	if err != nil {
		return nil, err
	}

	// Global assignments are preserved by the transfer; only destination-owned receivers are selectable.
	var choices []signal.ReceiverMetadata
	for _, receiver := range receivers {
		if receiver.GroupID == destination {
			choices = append(choices, receiver)
		}
	}

	return choices, nil
}
