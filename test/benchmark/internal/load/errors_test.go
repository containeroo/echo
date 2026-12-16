package load

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"syscall"
	"testing"
)

func TestTransportError(t *testing.T) {
	t.Parallel()
	t.Run("wrapped descriptor exhaustion", func(t *testing.T) {
		t.Parallel()

		err := &url.Error{
			Op:  "Post",
			URL: "http://example.test/ping/secret",
			Err: fmt.Errorf("dial: %w", syscall.EMFILE),
		}
		if got := transportError(err); got != "file descriptor exhaustion" {
			t.Fatal(got)
		}
	})
	t.Run("reset", func(t *testing.T) {
		t.Parallel()
		if got := transportError(syscall.ECONNRESET); got != "connection reset" {
			t.Fatal(got)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		t.Parallel()
		if got := transportError(context.DeadlineExceeded); got != "timeout" {
			t.Fatal(got)
		}
	})
	t.Run("EOF", func(t *testing.T) {
		t.Parallel()
		if got := transportError(io.ErrUnexpectedEOF); got != "EOF" {
			t.Fatal(got)
		}
	})
	t.Run("canceled", func(t *testing.T) {
		t.Parallel()
		if got := transportError(context.Canceled); got != "canceled" {
			t.Fatal(got)
		}
	})
	t.Run("bounded unknown error", func(t *testing.T) {
		t.Parallel()
		if got := transportError(fmt.Errorf("sensitive data")); got != "other transport error" {
			t.Fatal(got)
		}
	})
}
