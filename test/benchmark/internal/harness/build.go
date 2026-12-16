package harness

import (
	"context"
	"fmt"

	"github.com/containeroo/echo/test/benchmark/internal/source"
)

// buildVerified records the source revision and rejects changes during compilation.
func (h *harness) buildVerified(ctx context.Context) error {
	before, err := source.Capture(ctx)
	if err != nil {
		return fmt.Errorf("unable to capture checkout state before building benchmark binaries: %w", err)
	}

	h.revision = before.Revision

	if before.Dirty {
		h.revision += "-dirty"
	}

	h.progress("Starting: " + h.settings.Output)

	if err := h.stack.Build(ctx); err != nil {
		return err
	}

	after, err := source.Capture(ctx)
	if err != nil {
		return fmt.Errorf("unable to capture checkout state after building benchmark binaries: %w", err)
	}

	return source.Compare(before, after)
}
