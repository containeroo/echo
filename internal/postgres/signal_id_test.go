package postgres

import (
	"testing"

	"github.com/containeroo/echo/internal/signal"
)

func TestSignalIDParameter(t *testing.T) {
	t.Parallel()
	const id = "abcdef01-2345-6789-abcd-ef0123456789"
	t.Run("canonical lowercase UUID", func(t *testing.T) {
		t.Parallel()
		if !signal.IsCanonicalID(id) || signalIDParameter(id) != id {
			t.Fatal("canonical identifier rejected")
		}
	})
	t.Run("zero UUID", func(t *testing.T) {
		t.Parallel()
		if !signal.IsCanonicalID("00000000-0000-0000-0000-000000000000") {
			t.Fatal("valid zero UUID rejected")
		}
	})
	t.Run("alias", func(t *testing.T) {
		t.Parallel()
		if signalIDParameter("backup") != nil {
			t.Fatal("alias must not be cast to UUID")
		}
	})
	t.Run("uppercase UUID", func(t *testing.T) {
		t.Parallel()
		if signal.IsCanonicalID("ABCDEF01-2345-6789-ABCD-EF0123456789") {
			t.Fatal("noncanonical spelling must not become a new ping address")
		}
	})
	t.Run("invalid hex", func(t *testing.T) {
		t.Parallel()
		if signal.IsCanonicalID("abcdef0g-2345-6789-abcd-ef0123456789") {
			t.Fatal("invalid UUID accepted")
		}
	})
	t.Run("misplaced separators", func(t *testing.T) {
		t.Parallel()
		if signal.IsCanonicalID("abcdef0-12345-6789-abcd-ef0123456789") {
			t.Fatal("noncanonical separators accepted")
		}
	})
	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		if signalIDParameter("") != nil {
			t.Fatal("empty identifier accepted")
		}
	})
}
