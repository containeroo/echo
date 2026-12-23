package cli

import (
	"fmt"
	"net"

	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/pkg/urlpolicy"
)

const (
	// defaultStatusPort defines the default status port.
	defaultStatusPort = 8083
	// defaultStatusRateLimit defines the default status rate limit.
	defaultStatusRateLimit = 100
)

// registerStatusFlags keeps the external sharing URL independent of listener selection.
func registerStatusFlags(tf *tinyflags.FlagSet, f *Flags, localhost net.IP) {
	tf.TCPAddrVar(&f.StatusListenAddress, "status-listen-address", &net.TCPAddr{IP: localhost, Port: defaultStatusPort}, "Address for public status pages and badges").
		Section(appkitconfig.SectionServer)
	tf.IntVar(&f.StatusRateLimit, "status-rate-limit", defaultStatusRateLimit, "Status requests per second per instance (0 disables)").
		Section(appkitconfig.SectionServer).
		Validate(tinyflags.Between(0, maxPingLimit))
	tf.StringVar(&f.StatusPublicURL, "status-public-url", "", "External status base URL for sharing controls").
		Section(appkitconfig.SectionServer).
		Placeholder("URL").
		Validate(func(value string) error {
			if _, err := urlpolicy.ParseBase(value); err != nil {
				return fmt.Errorf("invalid status public URL: %w", err)
			}
			return nil
		})
}
