package signal

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/security"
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
	// Repository supplies the operations outside this fixture.
	Repository
	// receiver supplies the resolved destination for test delivery.
	receiver Receiver
	// err carries the operation's error for assertions.
	err error
	// loadedID records which receiver the service requested.
	loadedID string
}

// ReceiverForTest records the destination lookup and returns its resolved settings.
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

// mutationFixture records validated signal and receiver writes.
type mutationFixture struct {
	// Repository supplies the operations outside this fixture.
	Repository
	// savedSignal captures the signal submitted for persistence.
	savedSignal Record
	// savedReceiver captures the receiver submitted for persistence.
	savedReceiver Receiver
	// err carries the operation's error for assertions.
	err error
	// calls tracks calls made by the code under test.
	calls int
}

// SaveSignal handles signal persistence for the request under test.
func (f *mutationFixture) SaveSignal(_ context.Context, m Record) (string, error) {
	f.savedSignal = m
	f.calls++
	return "signal-id", f.err
}

// SaveReceiver handles receiver persistence for the request under test.
func (f *mutationFixture) SaveReceiver(_ context.Context, r Receiver) (string, error) {
	f.savedReceiver = r
	f.calls++
	return "receiver-id", f.err
}

func TestSaveSignal(t *testing.T) {
	t.Parallel()

	t.Run("valid definition reaches persistence unchanged", func(t *testing.T) {
		t.Parallel()

		repo := &mutationFixture{}
		service := New(repo, nil, nil, nil)
		record := Record{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Secure:        true,
			PingTokenHash: security.Digest("test credential"),
		}
		id, err := service.SaveSignal(t.Context(), record)
		require.NoError(t, err)
		assert.Equal(t, "signal-id", id)
		assert.Equal(t, record, repo.savedSignal)
		assert.Equal(t, 1, repo.calls)
	})

	t.Run("insecure signal cannot supply a digest", func(t *testing.T) {
		t.Parallel()

		repo := &mutationFixture{}
		_, err := New(repo, nil, nil, nil).SaveSignal(t.Context(), Record{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			PingTokenHash: security.Digest("test credential"),
		})
		var field *FieldError
		require.ErrorAs(t, err, &field)
		assert.Equal(t, "ping_token", field.Field)
		assert.Zero(t, repo.calls)
	})

	t.Run("negative runtime rejected", func(t *testing.T) {
		t.Parallel()

		repo := &mutationFixture{}
		_, err := New(repo, nil, nil, nil).SaveSignal(t.Context(), Record{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			MaxRuntime:    -time.Second,
		})
		var field *FieldError
		require.ErrorAs(t, err, &field)
		assert.Equal(t, "max_runtime", field.Field)
		assert.Zero(t, repo.calls)
	})

	t.Run("missing title rejected", func(t *testing.T) {
		t.Parallel()

		_, err := New(nil, nil, nil, nil).SaveSignal(t.Context(), Record{ExpectedEvery: time.Hour})
		var field *FieldError
		require.ErrorAs(t, err, &field)
		assert.Equal(t, "title", field.Field)
	})

	t.Run("repository conflict preserved", func(t *testing.T) {
		t.Parallel()

		repo := &mutationFixture{err: group.ErrForbidden}
		_, err := New(repo, nil, nil, nil).SaveSignal(t.Context(), Record{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
		})
		require.ErrorIs(t, err, group.ErrForbidden)
	})
}

func TestSaveReceiver(t *testing.T) {
	t.Parallel()

	t.Run("validator failure prevents persistence", func(t *testing.T) {
		t.Parallel()

		repo := &mutationFixture{}
		failure := errors.New("invalid delivery configuration")
		service := New(repo, func(Receiver) error { return failure }, nil, nil)
		_, err := service.SaveReceiver(t.Context(), Receiver{Name: "Operations", Kind: ReceiverWebhook})
		require.ErrorIs(t, err, ErrInvalid)
		require.ErrorIs(t, err, failure)
		assert.Zero(t, repo.calls)
	})

	t.Run("invalid signing key cannot reach adapter", func(t *testing.T) {
		t.Parallel()

		repo := &mutationFixture{}
		_, err := New(repo, nil, nil, nil).SaveReceiver(t.Context(), Receiver{
			Name:     "Operations",
			Kind:     ReceiverWebhook,
			Settings: ReceiverSettings{SigningKey: "short"},
		})
		var field *FieldError
		require.ErrorAs(t, err, &field)
		assert.Equal(t, "signing_key", field.Field)
		assert.Zero(t, repo.calls)
	})

	t.Run("retaining key requires existing webhook", func(t *testing.T) {
		t.Parallel()

		_, err := New(nil, nil, nil, nil).SaveReceiver(t.Context(), Receiver{
			Name:           "Operations",
			Kind:           ReceiverWebhook,
			KeepSigningKey: true,
		})
		var field *FieldError
		require.ErrorAs(t, err, &field)
		assert.Equal(t, "signing_key", field.Field)
	})

	t.Run("valid receiver persists original definition", func(t *testing.T) {
		t.Parallel()

		repo := &mutationFixture{}
		receiver := Receiver{
			Name:     "Operations",
			Kind:     ReceiverWebhook,
			Settings: ReceiverSettings{URL: "https://example.test"},
		}
		service := New(repo, func(r Receiver) error { assert.Equal(t, receiver.Settings.URL, r.Settings.URL); return nil }, nil, nil)
		id, err := service.SaveReceiver(t.Context(), receiver)
		require.NoError(t, err)
		assert.Equal(t, "receiver-id", id)
		assert.Equal(t, receiver, repo.savedReceiver)
		assert.Equal(t, 1, repo.calls)
	})
}
