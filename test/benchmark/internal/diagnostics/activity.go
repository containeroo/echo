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
SELECT jsonb_build_object(
    'activity', (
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
        ) a
    ),
    'history', (
        SELECT jsonb_build_object(
            'at', statement_timestamp(),
            'estimated_live_events', stats.n_live_tup,
            'estimated_dead_events', stats.n_dead_tup,
            'pruned_pings', m.pruned_ping_events,
            'event_relation_bytes', pg_total_relation_size(stats.relid)
        )
        FROM pg_stat_user_tables stats
        CROSS JOIN maintenance_status m
        WHERE stats.relid = coalesce(to_regclass('signal_pings'), 'signal_events'::regclass) AND m.singleton
    )
)`

// activitySample reads activity and inexpensive retention observations in one diagnostic query.
type activitySample struct {
	// Activity holds current backend observations.
	Activity []report.BackendActivity `json:"activity"`
	// History records approximate event counts and exact committed pruning progress.
	History report.HistorySample `json:"history"`
}

// activityResult contains completed observations or a failed sampling command.
type activityResult struct {
	// samples counts completed snapshots.
	samples int
	// activity holds grouped backend observations.
	activity []report.BackendActivity
	// history contains the periodic history observations.
	history []report.HistorySample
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

		var sample activitySample

		if err := json.Unmarshal(output, &sample); err != nil {
			result.err = fmt.Errorf("decode backend activity: %w", err)
			return result
		}

		mergeActivity(counts, sample.Activity)
		if !sample.History.At.IsZero() {
			result.history = append(result.history, sample.History)
		}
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
