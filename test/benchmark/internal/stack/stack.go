package stack

import (
	"context"
	"fmt"
)

// Start provisions PostgreSQL before starting role-specific Echo replicas.
func (h *Stack) Start(ctx context.Context) error {
	if err := h.startPostgres(ctx); err != nil {
		return err
	}

	token, err := credential(ctx, "-hex", "32")
	if err != nil {
		return err
	}

	key, err := credential(ctx, "-base64", "24")
	if err != nil {
		return err
	}

	for _, replica := range h.replicaPlan() {
		if err := h.startReplica(ctx, replica, token, key); err != nil {
			return fmt.Errorf("start replica %d: %w", replica.number, err)
		}
	}

	return nil
}
