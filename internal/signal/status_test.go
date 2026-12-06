package signal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestStatusDue(t *testing.T) {
	t.Parallel()

	first := time.Date(2026, 3, 23, 7, 12, 0, 0, time.UTC)
	s := Schedule{ExpectedEvery: time.Minute, GracePeriod: time.Second}
	expected := first.Add(s.ExpectedEvery)

	t.Run("waiting before first ping", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, Waiting, s.StatusDue(nil, first.Add(24*time.Hour)))
	})

	t.Run("active at first ping", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, Active, s.StatusDue(&expected, first))
	})

	t.Run("active at expected time within grace", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, Active, s.StatusDue(&expected, first.Add(time.Minute)))
	})

	t.Run("active until grace expires", func(t *testing.T) {
		t.Parallel()

		status := s.StatusDue(&expected, first.Add(time.Minute+time.Second-time.Nanosecond))
		assert.Equal(t, Active, status)
	})

	t.Run("missing at grace expiry", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, Missing, s.StatusDue(&expected, first.Add(time.Minute+time.Second)))
	})

	t.Run("missing at deadline without grace", func(t *testing.T) {
		t.Parallel()

		status := (Schedule{ExpectedEvery: time.Minute}).StatusDue(&expected, first.Add(time.Minute))
		assert.Equal(t, Missing, status)
	})
}
