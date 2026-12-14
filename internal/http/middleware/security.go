package middleware

import (
	"net/http"
	"net/url"
	"strings"

	httpkitmiddleware "github.com/containeroo/httpkit/middleware"
)

// SecurityHeaders applies the browser policy or the stricter machine-report policy.
func SecurityHeaders() httpkitmiddleware.Middleware {
	browser := httpkitmiddleware.SecurityHeaders(http.Header{
		"Content-Security-Policy": {"default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self'; img-src 'self' data:; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"},
		"X-Content-Type-Options":  {"nosniff"},
		"Referrer-Policy":         {"same-origin"},
		"X-Frame-Options":         {"DENY"},
		"Cache-Control":           {"no-store"},
	})
	machine := httpkitmiddleware.SecurityHeaders(http.Header{
		"Content-Security-Policy": {"default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"},
		"X-Content-Type-Options":  {"nosniff"},
		"Referrer-Policy":         {"no-referrer"},
		"X-Frame-Options":         {"DENY"},
		"Cache-Control":           {"no-store"},
	})

	return func(next http.Handler) http.Handler {
		browserHandler := browser(next)
		machineHandler := machine(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The deployment prefix has already been stripped. Use the stricter
			// policy for the ping namespace, including redirects and errors.
			if r.URL.Path == "/ping" || strings.HasPrefix(r.URL.Path, "/ping/") {
				machineHandler.ServeHTTP(w, r)
				return
			}
			browserHandler.ServeHTTP(w, r)
		})
	}
}

// RejectCrossSiteWrites requires a valid public origin for state-changing browser requests.
func RejectCrossSiteWrites(publicURL string) httpkitmiddleware.Middleware {
	expected, _ := url.Parse(publicURL)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isReadOnlyMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}

			if !matchesPublicOrigin(r, expected) {
				http.Error(w, "Cross-origin form submission denied.", http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// isReadOnlyMethod identifies methods that do not require a browser write-origin check.
func isReadOnlyMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

// matchesPublicOrigin compares the request origin to the configured browser-visible origin.
func matchesPublicOrigin(r *http.Request, expected *url.URL) bool {
	return expected != nil &&
		expected.Host != "" &&
		requestOrigin(r) == expected.Scheme+"://"+expected.Host
}

// requestOrigin prefers Origin and falls back to a credential-free Referer.
func requestOrigin(r *http.Request) string {
	if origin := r.Header.Get("Origin"); origin != "" {
		return origin
	}

	referer, err := url.Parse(r.Header.Get("Referer"))
	if err != nil || referer.User != nil {
		return ""
	}

	return referer.Scheme + "://" + referer.Host
}
