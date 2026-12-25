package config

import (
	"errors"
	"net/url"
	"strconv"
	"time"

	"github.com/containeroo/echo/test/internal/profile/protocol"
)

const (
	// minProfileTokenBytes bounds the minimum authentication token length.
	minProfileTokenBytes = 32
	// maxTCPPort is the highest valid TCP port.
	maxTCPPort = 65_535
)

// errProfileEndpoint describes an invalid profiling listener address.
var errProfileEndpoint = errors.New("profiling URL must use http://127.0.0.1 with an explicit port")

// Profiling configures one capture from the first ingestion replica of the isolated fixture.
type Profiling struct {
	// Mode selects the runtime profile; empty disables collection.
	Mode string
	// URL is the host-loopback profiling listener address.
	URL string
	// Duration controls the timed capture or delay before a heap snapshot.
	Duration time.Duration
	// Token authenticates the disposable profiling listener; never included in reports.
	Token string
}

// Validate ensures sampling is bounded and the collector cannot target non-loopback endpoints.
func (p Profiling) Validate(window time.Duration, output string) error {
	if p.Mode == "" {
		if p.URL != "" {
			return errors.New("profiling URL requires a profile mode")
		}
		return nil
	}

	mode := protocol.Mode(p.Mode)
	if !mode.Valid() || !mode.ValidDuration(p.Duration) {
		return errors.New("profiling requires a supported mode and a whole-second duration between 1s and 60s (trace at most 10s)")
	}

	if p.Duration+protocol.StartDelay+protocol.EndMargin > window {
		return errors.New("measurement must be at least two seconds longer than the profiling duration")
	}

	if output == "" || len(p.Token) < minProfileTokenBytes {
		return errors.New("profiling requires a JSON output file and a token of at least 32 bytes")
	}
	return validateProfileURL(p.URL)
}

// validateProfileURL restricts credential transmission to the runner's IPv4 loopback listener.
func validateProfileURL(address string) error {
	parsed, err := url.Parse(address)
	if err != nil {
		return errors.New("invalid profiling URL")
	}

	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		return errProfileEndpoint
	}

	if !validProfileEndpoint(parsed, port) {
		return errProfileEndpoint
	}

	if hasProfileURLExtras(parsed) {
		return errors.New("profiling URL must not contain credentials, paths, queries or fragments")
	}
	return nil
}

// validProfileEndpoint restricts captures to an explicit IPv4 loopback HTTP port.
func validProfileEndpoint(address *url.URL, port int) bool {
	return address.Scheme == "http" && address.Hostname() == "127.0.0.1" && port >= 1 && port <= maxTCPPort
}

// hasProfileURLExtras rejects credentials and request-specific URL components.
func hasProfileURLExtras(address *url.URL) bool {
	return address.User != nil || address.Path != "" || address.RawQuery != "" || address.ForceQuery || address.Fragment != ""
}
