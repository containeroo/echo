package security

import (
	"context"
	"errors"
	"io"
	"net"

	"github.com/containeroo/echo/pkg/ascii"
)

const (
	// diagnosticCodeLength defines the diagnostic code length.
	diagnosticCodeLength = 5
)

// ErrorKind classifies operational failures without returning error messages that may contain credentials.
func ErrorKind(err error) string {
	switch {
	case err == nil:
		return "none"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "connection_closed"
	}

	var state interface{ SQLState() string }
	if errors.As(err, &state) && validSQLState(state.SQLState()) {
		return "sqlstate_" + state.SQLState()
	}
	if network, ok := errors.AsType[net.Error](err); ok {
		if network.Timeout() {
			return "network_timeout"
		}
		return "network_failure"
	}
	return "backend_failure"
}

// validSQLState accepts only the five-character database error code, never driver error text.
func validSQLState(code string) bool {
	if len(code) != diagnosticCodeLength {
		return false
	}
	return ascii.All(code, ascii.IsUpperAlphanumeric[byte], "")
}
