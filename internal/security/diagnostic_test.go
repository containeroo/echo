package security

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

type sqlStateFixture string

func (e sqlStateFixture) Error() string    { return "secret database message" }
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
