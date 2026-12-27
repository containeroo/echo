package postgres

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/pkg/protocol"
)

func TestSynchronousReportAdmission(t *testing.T) {
	t.Parallel()

	t.Run("rejects excess reports before database access", func(t *testing.T) {
		t.Parallel()
		s := &Store{synchronousReports: make(chan struct{}, 1)}
		require.NoError(t, s.admitSynchronousReport(t.Context()))
		require.ErrorIs(t, s.ReportExecution(t.Context(), "signal", "", protocol.RunReport{Action: protocol.RunSuccess}), ingestion.ErrUnavailable)
		require.ErrorIs(t, s.Ping(t.Context(), "signal", ""), ingestion.ErrUnavailable)
		require.ErrorIs(t, s.Fail(t.Context(), "signal", ""), ingestion.ErrUnavailable)
		<-s.synchronousReports
		require.NoError(t, s.admitSynchronousReport(t.Context()))
		<-s.synchronousReports
	})

	t.Run("rejects cancelled requests without reserving capacity", func(t *testing.T) {
		t.Parallel()
		s := &Store{synchronousReports: make(chan struct{}, 1)}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		require.ErrorIs(t, s.admitSynchronousReport(ctx), context.Canceled)
		require.Empty(t, s.synchronousReports)
	})
}
