package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/require"
)

func TestReportLimits(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Report limits"))
	s.SetReportLimits(ingestion.ReportLimits{Signal: 1, Group: 1})
	require.NoError(t, s.EnablePingBatching(ingestion.DefaultConfig(), nil))
	require.Nil(t, s.pingQueue)
	token, err := security.Generate()
	require.NoError(t, err)
	a := createSignal(t, s, ctx, signal.SaveRequest{Title: "A", PingAlias: "job-a", ExpectedEvery: time.Hour, Secure: true, PingTokenHash: security.Digest(token)})
	b := createSignal(t, s, ctx, signal.SaveRequest{Title: "B", ExpectedEvery: time.Hour})
	require.ErrorIs(t, s.Ping(ctx, a.ID, "wrong"), signal.ErrUnauthorized)
	require.NoError(t, s.Ping(ctx, a.PingAlias, token))

	// Freeze the two counters across the assertions, then expire each independently.
	_, err = s.db.Exec(ctx, `UPDATE signal_report_limits SET started_at = now() + interval '1 minute';
UPDATE group_report_limits SET started_at = now() + interval '1 minute'`)
	require.NoError(t, err)
	require.ErrorIs(t, s.Ping(ctx, b.ID, ""), signal.ErrRateLimited)
	_, err = s.db.Exec(ctx, "UPDATE group_report_limits SET started_at = now() - interval '2 seconds'")
	require.NoError(t, err)
	require.ErrorIs(t, s.Fail(ctx, a.ID, token), signal.ErrRateLimited)
	require.NoError(t, s.Ping(ctx, b.ID, ""))
	assertPingHistory(t, s, ctx, b.ID, 1, 0)
}
