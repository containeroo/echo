package postgres

import (
	"context"
	"fmt"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/report"
)

// ringSnapshotSQL reconciles every signal against its sequence in one MVCC snapshot.
// A slot's latest sequence must be in the live window and end the slot unless
// it is the current head. Only the final slot may have reduced capacity.
const ringSnapshotSQL = `
WITH slots AS (
    SELECT signal_id, slot, sequence, cardinality(timestamps) AS entries,
           least(16, %[1]d - slot * 16) AS capacity,
           mod(sequence - 1, %[1]d) AS position
    FROM signal_pings
), history AS (
    SELECT signal_id, sum(entries) AS retained, min(sequence) AS oldest_head,
           max(sequence) AS latest,
           count(*) FILTER (WHERE position + 1 <> slot * 16 + capacity) AS partial_heads,
           bool_and(position / 16 = slot AND entries = least(capacity, sequence - slot * 16)) AS valid
    FROM slots GROUP BY signal_id
), totals AS (
    SELECT coalesce(sum(h.retained), 0) AS retained,
           coalesce(sum(greatest(0, s.ping_sequence - %[1]d)), 0) AS overwritten,
           coalesce(sum(s.ping_sequence), 0) AS issued,
           count(*) FILTER (WHERE coalesce(h.latest, 0) <> s.ping_sequence
               OR coalesce(h.retained, 0) <> least(s.ping_sequence, %[1]d)
               OR h.oldest_head <= s.ping_sequence - %[1]d
               OR NOT h.valid
               OR h.partial_heads <> CASE WHEN mod(s.ping_sequence, %[1]d) = 0
                    OR mod(mod(s.ping_sequence, %[1]d), 16) = 0 THEN 0 ELSE 1 END) AS invalid
    FROM signal_state s LEFT JOIN history h ON h.signal_id = s.id
)
SELECT retained, overwritten, issued, invalid, m.pruned_ping_events,
       (SELECT count(*) FROM signal_events WHERE kind = 'ping')
FROM totals CROSS JOIN maintenance_status m WHERE m.singleton
`

// ringSnapshot counts logical timestamps rather than the physical array rows.
func ringSnapshot(ctx context.Context, db config.Database) (report.PingHistoryCounts, error) {
	query := fmt.Sprintf(ringSnapshotSQL, db.PingHistoryLimit)
	raw, err := Query(ctx, db.Container, query)
	if err != nil {
		return report.PingHistoryCounts{}, err
	}
	return decodeRingSnapshot(string(raw))
}

// decodeRingSnapshot keeps replacements separate from maintenance deletions.
func decodeRingSnapshot(raw string) (report.PingHistoryCounts, error) {
	var counts report.PingHistoryCounts
	var issued, invalid, legacy int64
	if _, err := fmt.Sscan(raw, &counts.Retained, &counts.Overwritten, &issued, &invalid, &counts.Pruned, &legacy); err != nil {
		return counts, fmt.Errorf("decode ring snapshot: %w", err)
	}
	if invalid != 0 || legacy != 0 || counts.Pruned != 0 || counts.Total() != issued {
		return counts, fmt.Errorf("ring mismatch: %d invalid signals, %d legacy pings, %d issued, %d retained, %d overwritten, %d deleted", invalid, legacy, issued, counts.Retained, counts.Overwritten, counts.Pruned)
	}
	counts.Excess = new(int64)
	return counts, nil
}
