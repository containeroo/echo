package signal

import "testing"

var signalIDResult bool

func BenchmarkSignalID(b *testing.B) {
	for _, tc := range []struct{ name, value string }{
		{"uuid", "abcdef01-2345-6789-abcd-ef0123456789"},
		{"alias", "nightly-backup"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				signalIDResult = IsCanonicalID(tc.value)
			}
		})
	}
}
