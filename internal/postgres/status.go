package postgres

import (
	"context"
	"errors"

	"github.com/containeroo/echo/internal/status"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// StatusReader queries only public projections. It cannot access Store methods.
type StatusReader struct {
	// db is shared in combined deployments and read-only in standalone deployments.
	db *pgxpool.Pool
}

// StatusReader borrows the application pool for a combined deployment.
func (s *Store) StatusReader() *StatusReader { return &StatusReader{db: s.db} }

// OpenStatus opens a standalone read-only pool without running migrations or loading secrets.
func OpenStatus(ctx context.Context, url string, maxConns, minIdleConns int32) (*StatusReader, error) {
	cfg, err := databasePoolConfig(url, maxConns, minIdleConns)
	if err != nil {
		return nil, err
	}

	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}

	reader := &StatusReader{db: pool}
	if err := reader.Ready(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return reader, nil
}

// Ready checks connectivity, migration availability and grants without scanning rows.
func (r *StatusReader) Ready(ctx context.Context) error {
	_, err := r.db.Exec(ctx, `
SELECT s.public_key, s.label, s.state, s.group_key, a.percentage
FROM published_status s LEFT JOIN published_availability a USING (public_key)
LIMIT 0
`)
	return err
}

// Close releases the dedicated standalone pool.
func (r *StatusReader) Close() { r.db.Close() }

// Lookup calculates availability only when the client needs the historical aggregate.
func (r *StatusReader) Lookup(ctx context.Context, key string, availability bool) (status.Summary, error) {
	query := `
SELECT public_key::text, label, state, NULL::float8, 0::bigint
FROM published_status
WHERE public_key = $1::text::uuid
`
	if availability {
		query = `
SELECT s.public_key::text, s.label, s.state, a.percentage::float8, coalesce(a.window_seconds, 0)
FROM published_status s
LEFT JOIN published_availability a USING (public_key)
WHERE s.public_key = $1::text::uuid
`
	}
	var item status.Summary
	err := r.db.QueryRow(ctx, query, key).Scan(&item.Key, &item.Label, &item.State, &item.Availability, &item.WindowSeconds)
	if errors.Is(err, pgx.ErrNoRows) {
		return status.Summary{}, status.ErrNotFound
	}
	return item, err
}

// Group returns only explicitly listed publications, ordered by their public labels.
func (r *StatusReader) Group(ctx context.Context, key string) ([]status.Summary, error) {
	rows, err := r.db.Query(ctx, `
SELECT public_key::text, label, state
FROM published_status
WHERE group_key = $1::text::uuid
ORDER BY label, public_key
`, key)
	if err != nil {
		return nil, err
	}

	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (status.Summary, error) {
		var item status.Summary
		err := row.Scan(&item.Key, &item.Label, &item.State)
		return item, err
	})
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, status.ErrNotFound
	}
	return items, nil
}
