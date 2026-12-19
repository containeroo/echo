package cli

import (
	"fmt"
	"net"

	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/pkg/urlpolicy"
)

// registerStatusFlags keeps the external sharing URL independent of listener selection.
func registerStatusFlags(tf *tinyflags.FlagSet, f *Flags, localhost net.IP) {
	tf.TCPAddrVar(&f.StatusListenAddress, "status-listen-address", &net.TCPAddr{IP: localhost, Port: 8083}, "Address for public status pages and badges").
		Section(appkitconfig.SectionServer)
	tf.IntVar(&f.StatusRateLimit, "status-rate-limit", 100, "Status requests per second per instance (0 disables)").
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
