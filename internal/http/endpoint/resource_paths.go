package endpoint

import "net/http"

// canonicalResourceRedirect retains unrelated query parameters while replacing legacy editor paths.
func canonicalResourceRedirect(p *Pages, w http.ResponseWriter, r *http.Request, path string) bool {
	values := r.URL.Query()
	if r.URL.Path == path && !values.Has("edit") {
		return false
	}
	values.Del("edit")
	if query := values.Encode(); query != "" {
		path += "?" + query
	}
	w.Header().Set("Cache-Control", "private, no-store")
	p.redirect(w, r, path)
	return true
}
