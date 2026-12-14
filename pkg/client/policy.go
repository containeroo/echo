package client

import (
	"errors"
	"net/url"
	"path"
	"strings"
)

// ValidateURL validates a signal's base reporting endpoint using the selected transport policy.
func ValidateURL(address string, opts ...Option) error {
	_, err := parsePingURL(address, resolveOptions(opts).allowInsecureHTTP)
	return err
}

// parsePingURL validates a base ping URL, retaining any configured route prefix.
func parsePingURL(address string, allowInsecureHTTP bool) (*url.URL, error) {
	parsed, err := url.Parse(address)
	if err != nil || strings.Contains(address, "#") || !isValidBaseURL(parsed) {
		return nil, errors.New("ping-url must be an absolute HTTP(S) /ping/<id> URL without credentials, query, fragment or encoded path")
	}
	if !allowedTransport(parsed) && (!allowInsecureHTTP || parsed.Scheme != "http") {
		return nil, errors.New("ping-url requires HTTPS for non-loopback hosts (use --allow-insecure-http to opt in to HTTP)")
	}
	if !validPingPath(parsed.Path) {
		return nil, errors.New("ping-url contains an invalid path")
	}
	parsed.Path = strings.TrimSuffix(parsed.Path, "/")
	if path.Base(path.Dir(parsed.Path)) != "ping" {
		return nil, errors.New("ping-url must end with /ping/<id>, without a reporting action")
	}
	return parsed, nil
}

// isValidBaseURL rejects ambiguous URL components and embedded credentials.
func isValidBaseURL(u *url.URL) bool {
	return u != nil &&
		u.Hostname() != "" &&
		(u.Scheme == "http" || u.Scheme == "https") &&
		u.User == nil &&
		u.Opaque == "" &&
		u.Fragment == "" &&
		u.RawFragment == "" &&
		u.RawQuery == "" &&
		!u.ForceQuery &&
		u.RawPath == "" &&
		u.EscapedPath() == u.Path
}

// validPingPath rejects ambiguous segments rather than silently normalizing them.
func validPingPath(value string) bool {
	if !strings.HasPrefix(value, "/") || strings.Contains(value, "//") {
		return false
	}
	trimmed := strings.TrimSuffix(value, "/")
	return trimmed != "" && path.Clean(trimmed) == trimmed
}
