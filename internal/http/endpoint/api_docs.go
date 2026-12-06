package endpoint

import (
	"net/http"

	apidocs "github.com/containeroo/echo/docs"
	"github.com/containeroo/echo/internal/http/response"
)

// referenceCSP permits Scalar's injected styles without relaxing other pages' policy.
const referenceCSP = "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

// APIDocs renders the browser-authenticated interactive REST API reference.
func APIDocs(p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", referenceCSP)
		p.render(r, w, http.StatusOK, &layoutData{
			Page:  "api-docs",
			Title: "API reference",
			User:  currentUser(r).Name,
		})
	}
}

// OpenAPI serves the deployment-specific contract to authenticated users and tokens.
func OpenAPI(p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		base := p.publicURL
		if base == "" {
			base = p.prefix
		}

		document, err := apidocs.Specification(base)
		if err != nil {
			p.logger.ErrorContext(r.Context(), "render OpenAPI specification", "error", err)
			response.Problem(w, http.StatusInternalServerError, "API specification unavailable.", nil)
			return
		}

		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		w.Header().Set("Cache-Control", "private, no-store")

		if _, err := w.Write(document); err != nil {
			p.logger.DebugContext(r.Context(), "write OpenAPI specification",
				"error", err,
			)
		}
	}
}
