package load

import (
	"context"
	"errors"
	"io"
	"net"
	"syscall"
)

// transportError classifies wrapped network errors without retaining URLs or unbounded error strings.
func transportError(err error) string {
	if kind := transportSystemError(err); kind != "" {
		return kind
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return "EOF"
	}
	var networkError net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &networkError) && networkError.Timeout()) {
		return "timeout"
	}
	var dnsError *net.DNSError
	if errors.As(err, &dnsError) {
		return "DNS error"
	}
	return "other transport error"
}

// transportSystemError identifies socket and descriptor failures by their wrapped errno.
func transportSystemError(err error) string {
	switch {
	case errors.Is(err, syscall.EMFILE), errors.Is(err, syscall.ENFILE):
		return "file descriptor exhaustion"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection reset"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, syscall.EPIPE):
		return "broken pipe"
	case errors.Is(err, syscall.EADDRNOTAVAIL), errors.Is(err, syscall.EADDRINUSE):
		return "local address unavailable"
	}
	return ""
}
