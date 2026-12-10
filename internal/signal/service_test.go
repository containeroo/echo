package signal

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidatePingAlias(t *testing.T) {
	t.Parallel()

	t.Run("empty alias disables custom ping", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, validatePingAlias(""))
	})

	t.Run("readable name is valid", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, validatePingAlias("nightly-backup-1"))
	})

	t.Run("single digit is valid", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, validatePingAlias("1"))
	})

	t.Run("uppercase is rejected", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, validatePingAlias("Backup"), ErrInvalid)
	})

	t.Run("path separators are rejected", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, validatePingAlias("backup/daily"), ErrInvalid)
	})

	t.Run("leading hyphen is rejected", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, validatePingAlias("-backup"), ErrInvalid)
	})

	t.Run("trailing hyphen is rejected", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, validatePingAlias("backup-"), ErrInvalid)
	})

	t.Run("generated UUID namespace is reserved", func(t *testing.T) {
		t.Parallel()

		validatePingAliasErr := validatePingAlias("8f22c2c2-fdbc-4c16-a8a1-48ae7726799c")
		require.ErrorIs(t, validatePingAliasErr, ErrInvalid)
	})
}

// receiverTestFixture records scoped loads and returns resolved settings or an error.
type receiverTestFixture struct {
	Repository
	receiver Receiver
	err      error
	loadedID string
}

func (f *receiverTestFixture) ReceiverForTest(_ context.Context, id string) (Receiver, error) {
	f.loadedID = id
	return f.receiver, f.err
}

func TestServiceTestReceiver(t *testing.T) {
	t.Parallel()

	t.Run("dispatches the resolved receiver once with a deadline", func(t *testing.T) {
		t.Parallel()

		repo := &receiverTestFixture{
			receiver: Receiver{
				ID: "ops",
				Settings: ReceiverSettings{
					URL: "https://example.org",
				},
			},
		}
		service := New(repo, nil, nil, testIconCatalog(t))
		calls := 0
		testReceiverErr := service.TestReceiver(t.Context(), "ops", func(ctx context.Context, r Receiver) error {
			calls++
			_, ok := ctx.Deadline()
			assert.True(t, ok)
			assert.Equal(t, repo.receiver, r)
			return nil
		})
		require.NoError(t, testReceiverErr)
		assert.Equal(t, "ops", repo.loadedID)
		assert.Equal(t, 1, calls)
	})

	t.Run("does not send when the receiver is inaccessible", func(t *testing.T) {
		t.Parallel()

		repo := &receiverTestFixture{err: group.ErrForbidden}
		service := New(repo, nil, nil, testIconCatalog(t))
		testReceiverErr := service.TestReceiver(t.Context(), "ops", func(context.Context, Receiver) error {
			t.Fatal("unexpected delivery")
			return nil
		})
		require.ErrorIs(t, testReceiverErr, group.ErrForbidden)
	})

	t.Run("rejects an invalid ID before loading settings", func(t *testing.T) {
		t.Parallel()

		repo := &receiverTestFixture{}
		service := New(repo, nil, nil, testIconCatalog(t))
		testReceiverErr := service.TestReceiver(t.Context(), "bad/id", func(context.Context, Receiver) error {
			t.Fatal("unexpected delivery")
			return nil
		})
		require.ErrorIs(t, testReceiverErr, ErrInvalid)
		assert.Empty(t, repo.loadedID)
	})

	t.Run("preserves bounded test diagnostics", func(t *testing.T) {
		t.Parallel()

		service := New(&receiverTestFixture{}, nil, nil, testIconCatalog(t))
		failure := &TestDeliveryError{
			StatusCode:       http.StatusOK,
			ResponseRejected: true,
			ErrorCode:        "channel_not_found",
		}
		err := service.TestReceiver(t.Context(), "ops", func(context.Context, Receiver) error {
			return failure
		})
		var result *TestDeliveryError

		require.ErrorAs(t, err, &result)
		assert.Equal(t, failure, result)
		assert.NotContains(t, err.Error(), failure.ErrorCode)
	})

	t.Run("redacts destination errors", func(t *testing.T) {
		t.Parallel()

		service := New(&receiverTestFixture{}, nil, nil, testIconCatalog(t))
		err := service.TestReceiver(t.Context(), "ops", func(context.Context, Receiver) error {
			return errors.New("private-destination-token")
		})
		require.ErrorIs(t, err, ErrTestDelivery)
		assert.NotContains(t, err.Error(), "private-destination-token")
	})
}

// reportFixture supplies persistence outcomes for signal report instrumentation.
type reportFixture struct {
	// Repository supplies the unused persistence methods.
	Repository
	// err is returned by both report operations.
	err error
}

// Ping returns the configured persistence result.
func (f *reportFixture) Ping(context.Context, string, string) error {
	return f.err
}

// Fail returns the configured persistence result.
func (f *reportFixture) Fail(context.Context, string, string) error {
	return f.err
}

// reportObserver captures accepted report kinds.
type reportObserver struct {
	// reports stores the accepted report kinds in order.
	reports []ReportKind
}

// RecordReport remembers one accepted report.
func (o *reportObserver) RecordReport(kind ReportKind) {
	o.reports = append(o.reports, kind)
}

func TestServiceReports(t *testing.T) {
	t.Parallel()

	t.Run("counts only successful persistence", func(t *testing.T) {
		t.Parallel()

		repo := &reportFixture{}
		observer := &reportObserver{}
		s := New(repo, nil, observer, testIconCatalog(t))
		require.NoError(t, s.Ping(t.Context(), "id", "token"))
		require.NoError(t, s.Fail(t.Context(), "id", "token"))

		repo.err = ErrUnauthorized
		require.ErrorIs(t, s.Ping(t.Context(), "id", "token"), ErrUnauthorized)
		require.ErrorIs(t, s.Fail(t.Context(), "id", "token"), ErrUnauthorized)
		assert.Equal(t, []ReportKind{ReportPing, ReportFailure}, observer.reports)
	})
}

func TestServiceReportsWithoutMetrics(t *testing.T) {
	t.Parallel()

	t.Run("omitted observer does not prevent persistence", func(t *testing.T) {
		t.Parallel()

		s := New(&reportFixture{}, nil, nil, testIconCatalog(t))
		require.NoError(t, s.Ping(t.Context(), "id", "token"))
		require.NoError(t, s.Fail(t.Context(), "id", "token"))
	})
}

func TestValidateReceiverAssignments(t *testing.T) {
	t.Parallel()

	t.Run("assigned receiver can be muted", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, ValidateReceiverAssignments(Record{
			Receivers:         []string{"a"},
			DisabledReceivers: []string{"a"},
		}))
	})

	t.Run("unassigned receiver cannot be muted", func(t *testing.T) {
		t.Parallel()

		assert.ErrorIs(t, ValidateReceiverAssignments(Record{
			Receivers:         []string{"a"},
			DisabledReceivers: []string{"b"},
		}), ErrInvalid)
	})
}
