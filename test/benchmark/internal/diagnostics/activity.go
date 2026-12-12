package diagnostics

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/report"
)

// activitySQL groups active and background processes without exposing their SQL or credentials.
const activitySQL = `
SELECT coalesce(jsonb_agg(to_jsonb(a)), '[]'::jsonb)
FROM (
    SELECT backend_type,
           coalesce(state, '') AS state,
           coalesce(wait_event_type, '') AS wait_type,
           coalesce(wait_event, '') AS wait_event,
           count(*) AS count
    FROM pg_stat_activity
    WHERE pid <> pg_backend_pid()
      AND (datname = current_database() OR datname IS NULL)
      AND (backend_type <> 'client backend' OR state IS DISTINCT FROM 'idle')
    GROUP BY 1, 2, 3, 4
) a`

// activityResult contains completed observations or a failed sampling command.
type activityResult struct {
	// samples counts completed snapshots.
	samples int
	// activity holds grouped backend observations.
	activity []report.BackendActivity
	// err reports a failed observation.
	err error
}

// sampleActivity collects independent observations until the measurement context ends.
func sampleActivity(ctx context.Context, container string, interval time.Duration) activityResult {
	counts := make(map[report.BackendActivity]int64)
	var result activityResult
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for ctx.Err() == nil {
		output, err := query(ctx, container, activitySQL)
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			result.err = err
			return result
		}
		var rows []report.BackendActivity
		if err := json.Unmarshal(output, &rows); err != nil {
			result.err = fmt.Errorf("decode backend activity: %w", err)
			return result
		}
		mergeActivity(counts, rows)
		result.samples++
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	result.activity = sortedActivity(counts)
	return result
}

// mergeActivity aggregates backend observations without retaining per-sample rows.
func mergeActivity(counts map[report.BackendActivity]int64, rows []report.BackendActivity) {
	for _, row := range rows {
		count := row.Count
		row.Count = 0
		counts[row] += count
	}
}

// sortedActivity returns deterministic descending observation counts.
func sortedActivity(counts map[report.BackendActivity]int64) []report.BackendActivity {
	rows := make([]report.BackendActivity, 0, len(counts))
	for row, count := range counts {
		row.Count = count
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b report.BackendActivity) int {
		if a.Count > b.Count {
			return -1
		}
		if a.Count < b.Count {
			return 1
		}
		return slices.Compare([]string{a.BackendType, a.State, a.WaitType, a.WaitEvent}, []string{b.BackendType, b.State, b.WaitType, b.WaitEvent})
	})
	return rows
}
