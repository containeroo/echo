// Package urlpolicy validates credential-bearing HTTP client endpoints.
package urlpolicy

import (
	"errors"
	"net/url"
	"path"
	"strings"
)

var (
	// ErrInvalidURL indicates that invalid absolute HTTP(S) URL.
	ErrInvalidURL = errors.New("invalid absolute HTTP(S) URL")
)

// ParseBase parses an absolute HTTP(S) URL without credentials, query, fragment or encoded path.
func ParseBase(address string) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil || strings.Contains(address, "#") || !validBase(u) {
		return nil, ErrInvalidURL
	}

	return u, nil
}

// validBase rejects URL components that could change the request destination or interpretation.
func validBase(u *url.URL) bool {
	if u == nil || u.Hostname() == "" {
		return false
	}

	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}

	return !hasCredentialsOrParameters(u) && !hasEncodedPath(u)
}

// hasCredentialsOrParameters reports whether a URL contains credentials or additional parameters.
func hasCredentialsOrParameters(u *url.URL) bool {
	return u.User != nil || u.Opaque != "" || u.RawQuery != "" ||
		u.ForceQuery || u.Fragment != "" || u.RawFragment != ""
}

// hasEncodedPath rejects path encodings that can have different meanings after decoding.
func hasEncodedPath(u *url.URL) bool {
	return u.RawPath != "" || u.EscapedPath() != u.Path
}

// AllowedTransport permits HTTPS, explicit loopback HTTP, or deliberately enabled remote HTTP.
func AllowedTransport(u *url.URL, allowHTTP bool) bool {
	if u == nil {
		return false
	}

	switch u.Scheme {
	case "https":
		return true
	case "http":
		return allowHTTP || IsLoopback(u.Hostname())
	default:
		return false
	}
}

// IsLoopback identifies the literal hosts allowed by Echo's local development policy.
func IsLoopback(host string) bool {
	switch host {
	case "localhost", "127.0.0.1", "::1":
		return true
	default:
		return false
	}
}

// ValidPath accepts an empty path or an absolute clean path with at most one trailing slash.
func ValidPath(value string) bool {
	if value == "" || value == "/" {
		return true
	}

	if !strings.HasPrefix(value, "/") || strings.Contains(value, "//") || strings.ContainsAny(value, "\\%") {
		return false
	}

	trimmed := strings.TrimSuffix(value, "/")

	return path.Clean(trimmed) == trimmed
}
