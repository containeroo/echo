package endpoint

import (
	"net/url"
	"testing"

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

	t.Run("rejects ranges longer than one bucket", func(t *testing.T) {
		t.Parallel()
		_, err := activityWindow(url.Values{"start": {start}, "end": {"2026-12-20T19:01:00.123457Z"}})
		require.ErrorIs(t, err, signal.ErrInvalid)
	})
}
