package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"syscall"
	"time"
)

// HTTPError describes a rejected report without retaining sensitive request or response data.
type HTTPError struct {
	// StatusCode is the HTTP response status.
	StatusCode int
	// RetryAfter is the server's requested minimum delay, when present and valid.
	RetryAfter time.Duration
	// HasRetryAfter distinguishes a valid zero delay from a missing or invalid header.
	HasRetryAfter bool
}

// Error describes the rejection without exposing its response body.
func (e *HTTPError) Error() string {
	if e.HasRetryAfter && e.Retryable() {
		return fmt.Sprintf("echo rejected report (HTTP %d; retry after %s)", e.StatusCode, e.RetryAfter)
	}
	return fmt.Sprintf("echo rejected report (HTTP %d)", e.StatusCode)
}

// Retryable reports whether the status is a retry candidate, subject to report safety and the retry budget.
func (e *HTTPError) Retryable() bool {
	switch e.StatusCode {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

// rejectedBeforeAdmission recognizes Echo's explicit overload responses, not ambiguous server failures.
func (e *HTTPError) rejectedBeforeAdmission() bool {
	return e.StatusCode == http.StatusTooManyRequests ||
		(e.StatusCode == http.StatusServiceUnavailable && e.HasRetryAfter)
}

// requestError retains only the retry classification of a transport failure.
type requestError struct {
	// temporary indicates a potentially recoverable transport failure.
	temporary bool
}

// Error returns a credential-safe transport diagnostic.
func (e *requestError) Error() string {
	return "echo report request failed (network error or timeout)"
}

// temporaryTransportError recognizes transient failures without exposing raw URLs or TLS diagnostics.
func temporaryTransportError(err error) bool {
	if dns, ok := errors.AsType[*net.DNSError](err); ok {
		return dns.IsTimeout || dns.IsTemporary
	}
	var network net.Error
	if errors.As(err, &network) && network.Timeout() {
		return true
	}
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNABORTED) || errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, syscall.ETIMEDOUT) || errors.Is(err, syscall.EHOSTUNREACH) ||
		errors.Is(err, syscall.ENETUNREACH)
}

// canRetry checks both the failure class and whether replay is safe for the report.
func canRetry(err error, replaySafe bool) bool {
	if response, ok := errors.AsType[*HTTPError](err); ok {
		return response.rejectedBeforeAdmission() || (replaySafe && response.Retryable())
	}
	if !replaySafe {
		return false
	}
	var request *requestError
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &request) && request.temporary)
}
