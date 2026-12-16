package config

import (
	"errors"
	"net/url"
	"strconv"
	"time"

	"github.com/containeroo/echo/test/internal/profile/protocol"
)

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

	if output == "" || len(p.Token) < 32 {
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
	if err != nil || port < 1 || port > 65535 || parsed.Hostname() != "127.0.0.1" || parsed.Scheme != "http" {
		return errors.New("profiling URL must use http://127.0.0.1 with an explicit port")
	}

	if parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return errors.New("profiling URL must not contain credentials, paths, queries or fragments")
	}
	return nil
}
