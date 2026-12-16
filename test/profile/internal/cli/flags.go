// Package cli parses the private profiling configuration.
package cli

import (
	"errors"
	"net"

	"github.com/containeroo/echo/test/internal/profile/protocol"
	"github.com/containeroo/tinyflags"
)

// Flags configures the optional private profiling listener.
type Flags struct {
	// Address is the profiling listener address.
	Address *net.TCPAddr
	// Mode selects the runtime collector.
	Mode protocol.Mode
	// Token authenticates capture requests.
	Token string
}

// Parse reads profiling environment variables independently of Echo's CLI.
func Parse() (Flags, error) {
	var flags Flags

	tf := tinyflags.NewFlagSet("profile", tinyflags.ContinueOnError)
	tf.EnvPrefix("ECHO_PROFILE_")
	tf.NoPositional()

	tf.TCPAddrVar(&flags.Address, "listen-address", &net.TCPAddr{
		IP:   net.IPv4(127, 0, 0, 1),
		Port: protocol.Port,
	}, "Private profiling listener")

	tinyflags.EnumVar(tf, &flags.Mode, "mode", "", "Runtime profile mode",
		"",
		protocol.ModeCPU,
		protocol.ModeAllocs,
		protocol.ModeHeap,
		protocol.ModeMutex,
		protocol.ModeBlock,
		protocol.ModeTrace,
	)

	tf.StringVar(&flags.Token, "token", "", "Private profiling bearer token").
		OverriddenValueMaskFn(tinyflags.MaskFirstLastLimit(5)).
		Validate(tinyflags.MinLength(32))

	if err := tf.Parse(nil); err != nil {
		return Flags{}, err
	}

	if (flags.Mode == "") != (flags.Token == "") {
		return Flags{}, errors.New("profiling mode and token must be set together")
	}

	return flags, nil
}
