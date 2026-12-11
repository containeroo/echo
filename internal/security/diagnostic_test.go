package security

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
)

type sqlStateFixture string

// Error supplies a sensitive diagnostic for redaction assertions.
func (e sqlStateFixture) Error() string { return "secret database message" }

// SQLState returns the database error code used for diagnostic classification.
func (e sqlStateFixture) SQLState() string { return string(e) }

func TestErrorKind(t *testing.T) {
	t.Parallel()

	t.Run("wrapped database error", func(t *testing.T) {
		t.Parallel()

		if got := ErrorKind(fmt.Errorf("private query: %w", sqlStateFixture("40P01"))); got != "sqlstate_40P01" {
			t.Fatalf("unexpected classification: %q", got)
		}
	})

	t.Run("cancellation", func(t *testing.T) {
		t.Parallel()

		if got := ErrorKind(context.Canceled); got != "canceled" {
			t.Fatalf("unexpected classification: %q", got)
		}
	})

	t.Run("arbitrary text is not exposed", func(t *testing.T) {
		t.Parallel()

		if got := ErrorKind(errors.New("private-token")); got != "backend_failure" {
			t.Fatalf("unexpected classification: %q", got)
		}
		if got := ErrorKind(sqlStateFixture("private-token")); got != "backend_failure" {
			t.Fatalf("unexpected classification: %q", got)
		}
	})
}

func TestErrorKindTransportFailures(t *testing.T) {
	t.Parallel()

	t.Run("nil", func(t *testing.T) { t.Parallel(); assert.Equal(t, "none", ErrorKind(nil)) })
	t.Run("deadline", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "deadline_exceeded", ErrorKind(fmt.Errorf("wrapped: %w", context.DeadlineExceeded)))
	})

	t.Run("closed connection", func(t *testing.T) { t.Parallel(); assert.Equal(t, "connection_closed", ErrorKind(io.ErrUnexpectedEOF)) })
	t.Run("network timeout", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "network_timeout", ErrorKind(&net.DNSError{Err: "private", IsTimeout: true}))
	})

	t.Run("network failure", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "network_failure", ErrorKind(&net.DNSError{Err: "private"}))
	})

	t.Run("invalid five character SQL state", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "backend_failure", ErrorKind(sqlStateFixture("a0000")))
	})
}
