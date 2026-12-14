package client

import (
	"errors"
	"net/url"
	"path"
	"strings"

	"github.com/containeroo/echo/pkg/urlpolicy"
)

// ValidateURL validates a signal's base reporting endpoint using the selected transport policy.
func ValidateURL(address string, opts ...Option) error {
	_, err := parsePingURL(address, resolveOptions(opts).allowInsecureHTTP)
	return err
}

// parsePingURL validates a base ping URL, retaining any configured route prefix.
func parsePingURL(address string, allowInsecureHTTP bool) (*url.URL, error) {
	parsed, err := urlpolicy.ParseBase(address)
	if err != nil {
		return nil, errors.New("ping-url must be an absolute HTTP(S) /ping/<id> URL without credentials, query, fragment or encoded path")
	}

	if !urlpolicy.AllowedTransport(parsed, allowInsecureHTTP) {
		return nil, errors.New("ping-url requires HTTPS for non-loopback hosts (use --allow-insecure-http to opt in to HTTP)")
	}

	if !urlpolicy.ValidPath(parsed.Path) {
		return nil, errors.New("ping-url contains an invalid path")
	}

	parsed.Path = strings.TrimSuffix(parsed.Path, "/")
	if path.Base(path.Dir(parsed.Path)) != "ping" {
		return nil, errors.New("ping-url must end with /ping/<id>, without a reporting action")
	}

	return parsed, nil
}
