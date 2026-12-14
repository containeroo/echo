package urlpolicy

import (
	"net/url"
	"testing"
)

func TestParseBase(t *testing.T) {
	t.Parallel()

	t.Run("accepts absolute HTTP(S) endpoints", func(t *testing.T) {
		t.Parallel()

		for _, address := range []string{"https://echo.example.com", "https://echo.example.com/tools/ping/job/", "http://[::1]:8080"} {
			if _, err := ParseBase(address); err != nil {
				t.Errorf("%s: %v", address, err)
			}
		}
	})

	t.Run("rejects credentials queries fragments encodings and unsupported schemes", func(t *testing.T) {
		t.Parallel()

		for _, address := range []string{"/ping/job", "https://", "https://user:private@echo.example.com", "https://echo.example.com?", "https://echo.example.com?key=value", "https://echo.example.com#", "https://echo.example.com#secret", "https://echo.example.com/%61", "https://echo.example.com/a%20b", "ftp://echo.example.com"} {
			if _, err := ParseBase(address); err == nil {
				t.Errorf("unexpected accepted URL: %s", address)
			}
		}
	})
}

func TestAllowedTransport(t *testing.T) {
	t.Parallel()

	t.Run("accepts HTTPS", func(t *testing.T) {
		t.Parallel()

		if !AllowedTransport(&url.URL{Scheme: "https", Host: "echo.example.com"}, false) {
			t.Fatal("HTTPS must be allowed")
		}
	})

	t.Run("accepts only explicit loopback hosts without HTTP opt-in", func(t *testing.T) {
		t.Parallel()

		for _, host := range []string{"localhost", "127.0.0.1", "[::1]"} {
			if !AllowedTransport(&url.URL{Scheme: "http", Host: host}, false) {
				t.Errorf("loopback rejected: %s", host)
			}
		}

		for _, host := range []string{"127.0.0.2", "echo.example.com", "192.0.2.1", "[2001:db8::1]", ""} {
			if AllowedTransport(&url.URL{Scheme: "http", Host: host}, false) {
				t.Errorf("non-explicit loopback accepted: %s", host)
			}
		}
	})

	t.Run("opt-in permits HTTP but not other schemes", func(t *testing.T) {
		t.Parallel()

		if !AllowedTransport(&url.URL{Scheme: "http", Host: "echo.example.com"}, true) {
			t.Fatal("explicit HTTP opt-in rejected")
		}

		if AllowedTransport(&url.URL{Scheme: "ftp", Host: "localhost"}, true) || AllowedTransport(nil, true) {
			t.Fatal("invalid transport accepted")
		}
	})
}

func TestValidPath(t *testing.T) {
	t.Parallel()

	t.Run("accepts clean paths", func(t *testing.T) {
		t.Parallel()

		for _, value := range []string{"", "/", "/tools", "/tools/echo/", "/ping/job"} {
			if !ValidPath(value) {
				t.Errorf("valid path rejected: %q", value)
			}
		}
	})

	t.Run("rejects ambiguous path segments", func(t *testing.T) {
		t.Parallel()

		for _, value := range []string{"tools", "//", "/tools//echo", "/tools/../echo", "/tools/./echo", "/tools//", "/tools\\echo", "/tools/%65cho"} {
			if ValidPath(value) {
				t.Errorf("ambiguous path accepted: %q", value)
			}
		}
	})
}
