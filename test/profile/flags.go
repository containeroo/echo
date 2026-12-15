package profile

import (
	"errors"
	"net"
	"strconv"

	"github.com/containeroo/echo/test/profile/protocol"
	"github.com/containeroo/tinyflags"
)

// Flags configures the optional private profiling listener.
type Flags struct {
	// Address is the profiling listener address.
	Address string
	// Mode selects the runtime collector.
	Mode protocol.Mode
	// Token authenticates capture requests.
	Token string
}

// parseFlags reads profiling environment variables independently of Echo's CLI.
func parseFlags() (Flags, error) {
	var flags Flags
	var mode string

	tf := tinyflags.NewFlagSet("profile", tinyflags.ContinueOnError)
	tf.EnvPrefix("ECHO_PROFILE_")
	tf.NoPositional()
	tf.StringVar(&flags.Address, "listen-address", net.JoinHostPort("", strconv.Itoa(protocol.Port)), "Private profiling listener")
	tf.StringVar(&mode, "mode", "", "Runtime profile mode")
	tf.StringVar(&flags.Token, "token", "", "Private profiling bearer token").OverriddenValueMaskFn(func(any) any { return "[redacted]" })

	if err := tf.Parse(nil); err != nil {
		return Flags{}, err
	}
	flags.Mode = protocol.Mode(mode)
	return flags, flags.validate()
}

// validate requires a supported mode and credential whenever profiling is enabled.
func (f Flags) validate() error {
	if f.Mode == "" && f.Token == "" {
		return nil
	}
	if !f.Mode.Valid() || len(f.Token) < 32 {
		return errors.New("profiling requires a supported mode and a token of at least 32 bytes")
	}
	return nil
}
