package endpoint

import (
	"net/http"

	"github.com/containeroo/echo/internal/http/response"
	"github.com/containeroo/echo/internal/security"
)

// Problem renders a server-controlled error message with the normal application shell.
func (p *Pages) Problem(r *http.Request, w http.ResponseWriter, status int, message string) {
	p.render(r, w, status, &layoutData{
		Title: http.StatusText(status),
		Page:  "error",
		User:  currentUser(r).Name,
		Error: message,
	})
}

// failure records a local backend failure and renders only the supplied safe message.
func (p *Pages) failure(r *http.Request, w http.ResponseWriter, err error, message string) {
	p.logger.ErrorContext(r.Context(), "Web UI request failed",
		"event", "webui_request_failed",
		"operation", message,
		"route", r.Pattern,
		"error_kind", security.ErrorKind(err),
	)
	p.formProblem(r, w, http.StatusInternalServerError, message, nil)
}

// formProblem serves enhanced forms and normal HTML submissions from the same handler.
func (p *Pages) formProblem(r *http.Request, w http.ResponseWriter, status int, message string, fields map[string]string) {
	if r.Header.Get("Accept") == "application/json" {
		response.Problem(w, status, message, fields)
		return
	}
	p.Problem(r, w, status, message)
}
