package bootstrap

import (
	"context"
	"errors"
)

// Ready checks PostgreSQL and, when enabled, the dispatcher notification session.
func (i *Infrastructure) Ready(ctx context.Context) error {
	if err := i.store.PingDatabase(ctx); err != nil {
		return err
	}
	if i.dispatcherEnabled && !i.dispatcherReady.Load() {
		return errors.New("dispatcher notification session unavailable")
	}
	return nil
}
