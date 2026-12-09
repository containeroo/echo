package signal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHistoryCursor(t *testing.T) {
	t.Parallel()

	t.Run("round trips timestamp and source", func(t *testing.T) {
		t.Parallel()

		c := HistoryCursor{
			At:     time.Date(2026, 12, 6, 8, 0, 0, 123000, time.UTC),
			Source: 1,
			ID:     42,
		}
		parsed, err := ParseHistoryCursor(c.Encode())
		require.NoError(t, err)
		assert.Equal(t, c, parsed)
	})

	t.Run("rejects invalid cursor", func(t *testing.T) {
		t.Parallel()

		_, err := ParseHistoryCursor("invalid!")
		assert.ErrorIs(t, err, ErrInvalid)

		_, err = ParseHistoryCursor((HistoryCursor{
			At:     time.Now(),
			Source: 2,
			ID:     1,
		}).Encode())
		assert.ErrorIs(t, err, ErrInvalid)
	})

	t.Run("rejects a zero timestamp in a nonempty cursor", func(t *testing.T) {
		t.Parallel()
		_, err := ParseHistoryCursor((HistoryCursor{Source: 1, ID: 1}).Encode())
		assert.ErrorIs(t, err, ErrInvalid)
	})
}

func TestHistoryEntry(t *testing.T) {
	t.Parallel()

	t.Run("formats recovery duration", func(t *testing.T) {
		t.Parallel()

		start := time.Now()
		e := HistoryEntry{
			Kind:        "restored",
			At:          start.Add(14 * time.Minute),
			OutageStart: &start,
		}

		assert.Equal(t, "14m0s", e.OutageDuration())

		e.OutageStart = nil

		assert.Empty(t, e.OutageDuration())
	})

	t.Run("distinguishes unknown coverage", func(t *testing.T) {
		t.Parallel()

		assert.False(t, (Availability{}).Measured())
		assert.Equal(t, "unknown", (AvailabilityDay{}).Class())

		p := 99.0

		assert.Equal(t, "missing", (AvailabilityDay{Percent: &p}).Class())
	})
}

func TestAvailabilityDayDescription(t *testing.T) {
	t.Parallel()

	from := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)
	until := from.Add(time.Hour)

	t.Run("describes measured uptime and downtime", func(t *testing.T) {
		t.Parallel()

		percent := 75.0
		day := AvailabilityDay{
			From:         from,
			Until:        until,
			MeasuredFrom: &from,
			Percent:      &percent,
		}

		assert.Contains(
			t,
			day.Description(),
			"75.00% available · 25.00% downtime over 1h0m0s of measured coverage",
		)
	})

	t.Run("does not invent downtime for unknown coverage", func(t *testing.T) {
		t.Parallel()

		day := AvailabilityDay{From: from, Until: until}

		assert.Contains(t, day.Description(), "No monitoring coverage")
		assert.NotContains(t, day.Description(), "downtime")
	})
}
