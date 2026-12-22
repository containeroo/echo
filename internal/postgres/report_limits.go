package postgres

import (
	"context"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
)

// SetReportLimits configures cluster-wide admission before ingestion starts.
func (s *Store) SetReportLimits(limits ingestion.ReportLimits) {
	s.reportLimits = limits
}

// consumeReportSQL starts a new one-second window on the first accepted report
// after expiry. A rejected report performs no counter update.
const consumeReportSQL = `
ON CONFLICT (id) DO UPDATE
SET used = CASE WHEN excluded.started_at >= counter.started_at + interval '1 second'
                THEN 1 ELSE counter.used + 1 END,
    started_at = CASE WHEN excluded.started_at >= counter.started_at + interval '1 second'
                      THEN excluded.started_at ELSE counter.started_at END
WHERE counter.used < $2 OR excluded.started_at >= counter.started_at + interval '1 second'
`

// consumeSignalSQL keys the allowance by the authenticated UUID regardless of address.
const consumeSignalSQL = `
INSERT INTO signal_report_limits AS counter (id, started_at, used)
VALUES ($1, statement_timestamp(), 1)
` + consumeReportSQL

// consumeGroupSQL resolves membership while the report transaction holds the signal lock.
const consumeGroupSQL = `
INSERT INTO group_report_limits AS counter (id, started_at, used)
SELECT group_id, statement_timestamp(), 1 FROM signals WHERE id = $1
` + consumeReportSQL

// admitReport charges only committed reports. A group refusal rolls back the signal charge.
func (s *Store) admitReport(ctx context.Context, tx pgx.Tx, id string) error {
	if s.reportLimits.Signal > 0 {
		if err := consumeReport(ctx, tx, consumeSignalSQL, id, s.reportLimits.Signal); err != nil {
			return err
		}
	}
	if s.reportLimits.Group > 0 {
		return consumeReport(ctx, tx, consumeGroupSQL, id, s.reportLimits.Group)
	}
	return nil
}

// consumeReport claims one slot in a shared counter or returns a public throttling error.
func consumeReport(ctx context.Context, tx pgx.Tx, query, id string, limit int) error {
	tag, err := tx.Exec(ctx, query, id, limit)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return signal.ErrRateLimited
	}
	return nil
}
