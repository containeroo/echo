package profile

import (
	"strings"
	"testing"

	"github.com/containeroo/echo/test/profile/protocol"
)

func TestParseFlags(t *testing.T) {
	t.Setenv("ECHO_PROFILE__LISTEN_ADDRESS", "127.0.0.1:6060")
	t.Setenv("ECHO_PROFILE__MODE", "heap")
	t.Setenv("ECHO_PROFILE__TOKEN", strings.Repeat("a", 32))
	flags, err := parseFlags()
	if err != nil {
		t.Fatal(err)
	}
	if flags.Mode != protocol.Heap || flags.Address != "127.0.0.1:6060" || len(flags.Token) != 32 {
		t.Fatal("profiling environment not parsed")
	}
	t.Run("rejects missing token", func(t *testing.T) {
		t.Setenv("ECHO_PROFILE__TOKEN", "")
		if _, err := parseFlags(); err == nil {
			t.Fatal("missing token accepted")
		}
	})
	t.Run("disabled", func(t *testing.T) {
		t.Setenv("ECHO_PROFILE__MODE", "")
		t.Setenv("ECHO_PROFILE__TOKEN", "")
		if _, err := parseFlags(); err != nil {
			t.Fatal(err)
		}
	})
}
