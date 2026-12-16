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
	status func(context.Context) (Status, error)
	run    func(context.Context) error
}

func (s maintenanceStore) MaintenanceStatus(ctx context.Context) (Status, error) {
	return s.status(ctx)
}

func (s maintenanceStore) RunMaintenance(ctx context.Context) error {
	return s.run(ctx)
}

func TestMaintenanceCycle(t *testing.T) {
	t.Parallel()

	t.Run("future deadline does not run maintenance", func(t *testing.T) {
		t.Parallel()

		store := maintenanceStore{
			status: func(context.Context) (Status, error) {
				return Status{Next: time.Now().Add(time.Hour)}, nil
			},
			run: func(context.Context) error {
				t.Fatal("unexpected maintenance run")
				return nil
			},
		}
		delay, ready := maintenanceCycle(t.Context(), store, slog.Default())
		assert.True(t, ready)
		assert.Positive(t, delay)
		assert.LessOrEqual(t, delay, requestPollInterval)
	})

	t.Run("count retention can run before general housekeeping", func(t *testing.T) {
		t.Parallel()

		pingDeadline := time.Now().Add(-time.Second)
		calls := 0
		store := maintenanceStore{
			status: func(context.Context) (Status, error) {
				return Status{Next: time.Now().Add(time.Hour), NextPing: &pingDeadline}, nil
			},
			run: func(context.Context) error {
				calls++
				return nil
			},
		}
		delay, ready := maintenanceCycle(t.Context(), store, slog.Default())
		assert.Zero(t, delay)
		assert.True(t, ready)
		assert.Equal(t, 1, calls)
	})

	t.Run("completed run reads another deadline immediately", func(t *testing.T) {
		t.Parallel()

		calls := 0
		store := maintenanceStore{
			status: func(context.Context) (Status, error) {
				return Status{Next: time.Now().Add(-time.Minute)}, nil
			},
			run: func(context.Context) error {
				calls++
				return nil
			},
		}
		delay, ready := maintenanceCycle(t.Context(), store, slog.Default())
		assert.Zero(t, delay)
		assert.True(t, ready)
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
		delay, ready := maintenanceCycle(t.Context(), store, logger)
		assert.Equal(t, maintenancePollRetryDelay, delay)
		assert.False(t, ready)
		assert.Contains(t, output.String(), "read maintenance deadline")
		assert.NotContains(t, output.String(), "private connection credentials")
	})

	t.Run("failed maintenance run is not ready", func(t *testing.T) {
		t.Parallel()

		store := maintenanceStore{
			status: func(context.Context) (Status, error) {
				return Status{}, nil
			},
			run: func(context.Context) error {
				return errors.New("maintenance failed")
			},
		}
		delay, ready := maintenanceCycle(t.Context(), store, slog.Default())
		assert.Equal(t, maintenancePollRetryDelay, delay)
		assert.False(t, ready)
	})

	t.Run("busy maintenance backs off without an error log", func(t *testing.T) {
		t.Parallel()

		var output bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&output, nil))
		store := maintenanceStore{
			status: func(context.Context) (Status, error) {
				return Status{}, nil
			},
			run: func(context.Context) error {
				return ErrBusy
			},
		}
		delay, ready := maintenanceCycle(t.Context(), store, logger)
		assert.Equal(t, maintenancePollRetryDelay, delay)
		assert.True(t, ready)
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
			run: func(context.Context) error {
				runs++
				return nil
			},
		}
		Run(ctx, store, slog.Default(), nil)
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
