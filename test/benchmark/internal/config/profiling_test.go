package config

import (
	"strings"
	"testing"
	"time"
)

func TestProfilingValidation(t *testing.T) {
	t.Parallel()
	settings := Profiling{
		Mode:     "cpu",
		URL:      "http://127.0.0.1:12345",
		Duration: 30 * time.Second,
		Token:    strings.Repeat("a", 64),
	}
	t.Run("valid", func(t *testing.T) {
		t.Parallel()
		if err := settings.Validate(time.Minute, "result.json"); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("disabled", func(t *testing.T) {
		t.Parallel()
		if err := (Profiling{}).Validate(time.Second, ""); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("window must contain capture", func(t *testing.T) {
		t.Parallel()
		if err := settings.Validate(31*time.Second, "result.json"); err == nil {
			t.Fatal("capture would overlap the end of measurement")
		}
	})
	t.Run("requires output and credentials", func(t *testing.T) {
		t.Parallel()
		if err := settings.Validate(time.Minute, ""); err == nil {
			t.Fatal("missing output accepted")
		}
		invalid := settings
		invalid.Token = ""
		if err := invalid.Validate(time.Minute, "result.json"); err == nil {
			t.Fatal("missing token accepted")
		}
	})
	t.Run("only literal loopback URLs", func(t *testing.T) {
		t.Parallel()
		for _, address := range []string{"http://localhost:12345", "http://192.0.2.1:12345", "http://127.0.0.1", "http://127.0.0.1:0", "http://127.0.0.1:65536", "https://127.0.0.1:12345", "http://user@127.0.0.1:12345", "http://127.0.0.1:12345/path", "http://127.0.0.1:12345?x=y", "http://127.0.0.1:12345#fragment"} {
			invalid := settings
			invalid.URL = address
			if err := invalid.Validate(time.Minute, "result.json"); err == nil {
				t.Fatalf("invalid URL accepted: %s", address)
			}
		}
	})
}
