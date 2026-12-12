package endpoint

import "net/http"

// canonicalResourceRedirect retains query parameters when switching to the authorized read-only view.
func canonicalResourceRedirect(p *Pages, w http.ResponseWriter, r *http.Request, path string) bool {
	values := r.URL.Query()
	if r.URL.Path == path {
		return false
	}
	if query := values.Encode(); query != "" {
		path += "?" + query
	}
	w.Header().Set("Cache-Control", "private, no-store")
	p.redirect(w, r, path)
	return true
}
