package postgres

import (
	"context"
	"errors"
	"hash/maphash"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/signal"
)

// beginAndLockSignals pipelines BEGIN and ordered locking while skipping contended signals.
func beginAndLockSignals(ctx context.Context, conn *pgx.Conn, requests []ingestion.Ping) (pgtype.FlatArray[pgtype.UUID], error) {
	ids, aliases, err := pingLockTargets(requests)
	if err != nil {
		return nil, err
	}

	query, args := pingLockQuery(ids, aliases, len(requests) > 1 && len(ids)+len(aliases) == 1)

	var batch pgx.Batch
	batch.Queue("BEGIN")
	batch.Queue(query, args...)

	results := conn.SendBatch(ctx, &batch)
	if _, err := results.Exec(); err != nil {
		return nil, errors.Join(err, results.Close())
	}
	rows, err := results.Query()
	if err != nil {
		return nil, errors.Join(err, results.Close())
	}
	locked, err := collectLockedIDs(rows, len(ids)+len(aliases))
	return locked, errors.Join(err, results.Close())
}

// pingLockQuery selects an index-friendly predicate while preserving ordered locking.
func pingLockQuery(ids pgtype.FlatArray[pgtype.UUID], aliases []string, wait bool) (string, []any) {
	const prefix = `SELECT id FROM signals WHERE `
	const suffix = ` ORDER BY id FOR UPDATE`
	var query string
	var args []any
	switch {
	case len(aliases) == 0:
		query = prefix + `id = ANY($1::uuid[])` + suffix
		args = []any{ids}
	case len(ids) == 0:
		query = prefix + `ping_alias = ANY($1::text[])` + suffix
		args = []any{aliases}
	default:
		query = prefix + `id = ANY($1::uuid[]) OR ping_alias = ANY($2::text[])` + suffix
		args = []any{ids, aliases}
	}
	if !wait {
		query += " SKIP LOCKED"
	}
	return query, args
}

// pingTargetSeed randomizes the distribution of public addresses.
var pingTargetSeed = maphash.MakeSeed()

// pingTargetSet stores one-based request positions so zero marks an empty slot.
// At most MaxBatchSize addresses occupy twice that many slots, so probing always terminates.
type pingTargetSet [2 * ingestion.MaxBatchSize]uint16

// pingTargetSlot returns the first slot to probe for an address.
func pingTargetSlot(address string) uint64 {
	return maphash.String(pingTargetSeed, address) % uint64(len(pingTargetSet{}))
}

// duplicate resolves hash collisions by comparing the original addresses.
func (seen *pingTargetSet) duplicate(requests []ingestion.Ping, index int) bool {
	address := requests[index].Address
	slot := pingTargetSlot(address)
	for seen[slot] != 0 {
		if requests[seen[slot]-1].Address == address {
			return true
		}
		slot = (slot + 1) % uint64(len(seen))
	}
	seen[slot] = uint16(index + 1)
	return false
}

// pingLockTargets separates canonical IDs from aliases for the ordered lock query.
func pingLockTargets(requests []ingestion.Ping) (pgtype.FlatArray[pgtype.UUID], []string, error) {
	// Keep the probing table at most half full, even for direct callers.
	if len(requests) > ingestion.MaxBatchSize {
		return nil, nil, errors.New("ping batch exceeds maximum size")
	}

	// Collapse only lock inputs. Authentication and event counts use the original requests.
	if samePingTarget(requests) {
		requests = requests[:1]
	}

	var seen pingTargetSet
	ids := make(pgtype.FlatArray[pgtype.UUID], 0, len(requests))
	var aliases []string
	for i, ping := range requests {
		if seen.duplicate(requests, i) {
			continue
		}

		// Only canonical lowercase IDs may bypass alias resolution.
		id, ok := signal.ParseCanonicalID(ping.Address)
		if !ok {
			aliases = append(aliases, ping.Address)
			continue
		}

		ids = append(ids, pgtype.UUID{Bytes: id, Valid: true})
	}
	return ids, aliases, nil
}

// samePingTarget identifies repeated requests that can share a single lock wait.
func samePingTarget(requests []ingestion.Ping) bool {
	if len(requests) < 2 {
		return false
	}
	for _, request := range requests[1:] {
		if request.Address != requests[0].Address {
			return false
		}
	}
	return true
}

// collectLockedIDs decodes lock results directly into preallocated UUID storage.
func collectLockedIDs(rows pgx.Rows, capacity int) (pgtype.FlatArray[pgtype.UUID], error) {
	defer rows.Close()
	locked := make(pgtype.FlatArray[pgtype.UUID], 0, capacity)

	for rows.Next() {
		locked = append(locked, pgtype.UUID{})
		if err := rows.Scan(&locked[len(locked)-1]); err != nil {
			return nil, err
		}
	}

	return locked, rows.Err()
}
