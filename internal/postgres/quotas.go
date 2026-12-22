package postgres

import (
	"context"

	"github.com/containeroo/echo/internal/group"
	"github.com/jackc/pgx/v5"
)

// SetGroupQuotas installs the resource ceilings before provisioning and serving requests.
func (s *Store) SetGroupQuotas(quotas group.Quotas) {
	s.quotas = quotas
}

const (
	// signalQuotaSQL checks for the last allowed signal in a destination group.
	signalQuotaSQL = "SELECT EXISTS (SELECT FROM signals WHERE group_id = $1 OFFSET $2)"
	// receiverQuotaSQL checks for the last allowed group receiver.
	receiverQuotaSQL = "SELECT EXISTS (SELECT FROM receivers WHERE group_id = $1 OFFSET $2)"
	// secretQuotaSQL checks for the last allowed group credential.
	secretQuotaSQL = "SELECT EXISTS (SELECT FROM secrets WHERE group_id = $1 OFFSET $2)"
)

// checkGroupQuota runs under the existing organization transaction lock so concurrent
// creates and transfers cannot both claim the last slot. Global resources are exempt.
func checkGroupQuota(ctx context.Context, tx pgx.Tx, groupID string, limit int, query string) error {
	if groupID == "" || limit == 0 {
		return nil
	}

	var full bool
	if err := tx.QueryRow(ctx, query, groupID, limit-1).Scan(&full); err != nil {
		return err
	}
	if full {
		return group.ErrQuota
	}
	return nil
}
