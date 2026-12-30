package frontend

import (
	"net/url"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/require"
)

func TestActivityWindow(t *testing.T) {
	t.Parallel()
	const start = "2026-12-19T19:01:00.123456Z"
	const end = "2026-12-20T19:01:00.123456Z"

	t.Run("cursor links retain both precise boundaries", func(t *testing.T) {
		t.Parallel()
		window, err := activityWindow(url.Values{"start": {start}, "end": {end}})
		require.NoError(t, err)

		data := historyData{Page: "signal-detail", Timeline: signal.HistoryPage{Next: "cursor"}}
		historyLinks(&data, signal.HistoryQuery{Window: window, Kind: "all"})
		link, err := url.Parse(data.HistoryOlder)
		require.NoError(t, err)
		require.Equal(t, start, link.Query().Get("start"))
		require.Equal(t, end, link.Query().Get("end"))
		require.Equal(t, "cursor", link.Query().Get("before"))
	})

	t.Run("rejects partial or reversed ranges", func(t *testing.T) {
		t.Parallel()
		_, err := activityWindow(url.Values{"start": {start}})
		require.ErrorIs(t, err, signal.ErrInvalid)

		_, err = activityWindow(url.Values{"start": {end}, "end": {start}})
		require.ErrorIs(t, err, signal.ErrInvalid)
	})

	t.Run("ranges larger than the maximum bar reject counts", func(t *testing.T) {
		t.Parallel()
		q, err := historyQuery(url.Values{"start": {start}, "end": {"2027-01-02T19:01:00Z"}}, "")
		require.NoError(t, err)
		require.False(t, q.Window.ValidBucket())
	})

	t.Run("rolling refresh and fixed pagination", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 21, 17, 0, 0, 0, time.UTC)
		window, err := historyWindow(url.Values{"period": {"7d"}}, now)
		require.NoError(t, err)
		require.Equal(t, now.AddDate(0, 0, -7), window.From)
		require.Equal(t, now, window.Until)

		data := historyData{Page: "history", Period: "7d", Timeline: signal.HistoryPage{Next: "older"}}
		historyLinks(&data, signal.HistoryQuery{Kind: "all", Window: window})
		require.Equal(t, "?kind=all&period=7d", data.HistoryNewest)
		require.NotContains(t, data.HistoryOlder, "period=")
		link, err := url.Parse(data.HistoryOlder)
		require.NoError(t, err)
		require.Equal(t, window.StartText(), link.Query().Get("start"))
		require.Equal(t, window.EndText(), link.Query().Get("end"))
	})

	t.Run("calendar days follow UTC", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 1, 1, 0, 30, 0, 0, time.FixedZone("CET", 3600))
		today, err := historyWindow(url.Values{"period": {"today"}}, now)
		require.NoError(t, err)
		require.Equal(t, "2025-12-31T00:00:00Z", today.StartText())
		require.Equal(t, "2026-01-01T00:00:00Z", today.EndText())

		yesterday, err := historyWindow(url.Values{"period": {"yesterday"}}, now)
		require.NoError(t, err)
		require.Equal(t, today.From, yesterday.Until)
		require.Equal(t, "2025-12-30T00:00:00Z", yesterday.StartText())
	})

	t.Run("rejects ambiguous or unknown quick ranges", func(t *testing.T) {
		t.Parallel()
		_, err := historyWindow(url.Values{"period": {"24h"}, "start": {start}, "end": {end}}, time.Now())
		require.ErrorIs(t, err, signal.ErrInvalid)

		_, err = historyWindow(url.Values{"period": {"invalid"}}, time.Now())
		require.ErrorIs(t, err, signal.ErrInvalid)
	})
}
