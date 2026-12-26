package runner

import (
	"testing"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/load"
	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	"github.com/stretchr/testify/require"
)

func TestVerifiedReportRejectsInconsistentTotal(t *testing.T) {
	t.Parallel()

	before := measurementSnapshot{metrics: []map[string]float64{{metrics.ReportCounter: 0}}}
	after := measurementSnapshot{metrics: []map[string]float64{{metrics.ReportCounter: 2}}}
	measured := load.Result{Successful: 3, Replicas: []int64{2}}

	_, err := verifiedReport(config.Config{}, 1, &measured, before, after)
	require.ErrorContains(t, err, "acknowledged 3 pings but replicas committed 2")
}
