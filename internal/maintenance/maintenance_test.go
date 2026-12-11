package maintenance

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// maintenanceStore delegates status reads and maintenance runs to test callbacks.
type maintenanceStore struct {
	// status controls the maintenance status lookup.
	status func(context.Context) (Status, error)
	// run controls the outcome of a maintenance run.
	run func(context.Context, bool) error
}

// MaintenanceStatus supplies the worker's view of the maintenance schedule.
func (s maintenanceStore) MaintenanceStatus(ctx context.Context) (Status, error) {
	return s.status(ctx)
}

// RunMaintenance delegates the requested maintenance run to the test callback.
func (s maintenanceStore) RunMaintenance(ctx context.Context, manual bool) error {
	return s.run(ctx, manual)
}

func TestMaintenanceCycle(t *testing.T) {
	t.Parallel()

	t.Run("future deadline does not run maintenance", func(t *testing.T) {
		t.Parallel()

		store := maintenanceStore{
			status: func(context.Context) (Status, error) {
				return Status{Next: time.Now().Add(time.Hour)}, nil
			},
			run: func(context.Context, bool) error {
				t.Fatal("unexpected maintenance run")
				return nil
			},
		}
		delay := maintenanceCycle(t.Context(), store, slog.Default())
		assert.Positive(t, delay)
		assert.LessOrEqual(t, delay, time.Hour)
	})

	t.Run("completed run reads another deadline immediately", func(t *testing.T) {
		t.Parallel()

		calls := 0
		store := maintenanceStore{
			status: func(context.Context) (Status, error) {
				return Status{Next: time.Now().Add(-time.Minute)}, nil
			},
			run: func(_ context.Context, manual bool) error {
				assert.False(t, manual)
				calls++
				return nil
			},
		}
		assert.Zero(t, maintenanceCycle(t.Context(), store, slog.Default()))
		assert.Equal(t, 1, calls)
	})

	t.Run("failed status read backs off without leaking error text", func(t *testing.T) {
		t.Parallel()

		var output bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&output, nil))
		store := maintenanceStore{
			status: func(context.Context) (Status, error) {
				return Status{}, errors.New("private connection credentials")
			},
		}
		assert.Equal(t, maintenancePollRetryDelay, maintenanceCycle(t.Context(), store, logger))
		assert.Contains(t, output.String(), "read maintenance deadline")
		assert.NotContains(t, output.String(), "private connection credentials")
	})

	t.Run("busy maintenance backs off without an error log", func(t *testing.T) {
		t.Parallel()

		var output bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&output, nil))
		store := maintenanceStore{
			status: func(context.Context) (Status, error) {
				return Status{}, nil
			},
			run: func(context.Context, bool) error {
				return ErrBusy
			},
		}
		assert.Equal(t, maintenancePollRetryDelay, maintenanceCycle(t.Context(), store, logger))
		assert.Empty(t, output.String())
	})
}

func TestRun(t *testing.T) {
	t.Parallel()

	t.Run("rereads deadline after completion and exits on cancellation", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		reads, runs := 0, 0
		store := maintenanceStore{
			status: func(context.Context) (Status, error) {
				reads++
				if reads == 2 {
					cancel()
					return Status{Next: time.Now().Add(time.Hour)}, nil
				}
				return Status{}, nil
			},
			run: func(context.Context, bool) error {
				runs++
				return nil
			},
		}
		Run(ctx, store, slog.Default())
		assert.Equal(t, 2, reads)
		assert.Equal(t, 1, runs)
	})

	t.Run("waiting stops on cancellation", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		require.False(t, waitForMaintenance(ctx, time.Hour))
	})
}
