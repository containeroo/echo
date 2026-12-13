package metrics

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIngestionObserver(t *testing.T) {
	t.Parallel()
	t.Run("disabled", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, NewRegistry(false, "test", nil).IngestionObserver())
	})
	t.Run("bounded reasons are initialized and counted", func(t *testing.T) {
		t.Parallel()
		r := NewRegistry(true, "test", nil)
		observer := r.IngestionObserver()
		require.NotNil(t, observer)
		output := scrape(t, r)
		for reason := range ingestion.FallbackReasonCount {
			assert.Contains(t, output, fmt.Sprintf(`echo_ingestion_fallback_reasons_total{reason=%q} 0`, reason.String()))
		}
		observer.ObserveBatch(4, ingestion.Result{
			Errors:    []error{nil, nil, nil, errors.New("failed fallback")},
			Committed: 1,
			Fallback:  3,
			FallbackReasons: ingestion.FallbackCounts{
				ingestion.FallbackDuplicateTarget:   2,
				ingestion.FallbackTargetUnavailable: 1,
			},
		}, time.Millisecond)
		observer.ObserveBatch(1, ingestion.Result{Errors: []error{nil}, Committed: 1}, time.Millisecond)
		output = scrape(t, r)
		assert.Contains(t, output, `echo_ingestion_fallback_reasons_total{reason="duplicate_target"} 2`)
		assert.Contains(t, output, `echo_ingestion_fallback_reasons_total{reason="target_unavailable"} 1`)
		assert.Contains(t, output, `echo_ingestion_fallback_reasons_total{reason="rollback"} 0`)
		assert.Contains(t, output, "echo_ingestion_fallback_pings_total 3\n")
		assert.Contains(t, output, "echo_ingestion_batched_pings_total 2\n")
		assert.Contains(t, output, "echo_ingestion_failed_pings_total 1\n")
	})
}
