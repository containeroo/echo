package signal

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/pkg/protocol"
)

// executionReportFixture records reports forwarded to the signal repository.
type executionReportFixture struct {
	Repository
	report  protocol.RunReport
	address string
	token   string
	err     error
	calls   int
}

func (f *executionReportFixture) ReportExecution(_ context.Context, address, token string, report protocol.RunReport) error {
	f.report, f.address, f.token = report, address, token
	f.calls++
	return f.err
}

func TestReportExecution(t *testing.T) {
	t.Parallel()

	t.Run("invalid action never reaches storage", func(t *testing.T) {
		t.Parallel()

		repo := &executionReportFixture{}
		observer := &reportObserver{}
		service := New(repo, nil, observer, nil)
		require.ErrorIs(t, service.ReportExecution(t.Context(), "backup", "token", protocol.RunReport{Action: "unknown"}), protocol.ErrInvalidRun)
		assert.Zero(t, repo.calls)
		assert.Empty(t, observer.reports)
	})

	t.Run("accepted reports count the correct kinds", func(t *testing.T) {
		t.Parallel()

		repo := &executionReportFixture{}
		observer := &reportObserver{}
		service := New(repo, nil, observer, nil)
		require.NoError(t, service.ReportExecution(t.Context(), "backup", "token", protocol.RunReport{Action: protocol.RunStart}))
		require.NoError(t, service.ReportExecution(t.Context(), "backup", "token", protocol.RunReport{Action: protocol.RunSuccess}))
		failure := protocol.RunReport{Action: protocol.RunFailure, FailureMessage: "Disk full"}
		require.NoError(t, service.ReportExecution(t.Context(), "backup", "token", failure))
		assert.Equal(t, []ReportKind{ReportStart, ReportPing, ReportFailure}, observer.reports)
		assert.Equal(t, failure, repo.report)
		assert.Equal(t, "backup", repo.address)
		assert.Equal(t, "token", repo.token)
		assert.Equal(t, 3, repo.calls)
	})

	t.Run("heartbeat and progress count separately", func(t *testing.T) {
		t.Parallel()
		repo := &executionReportFixture{}
		observer := &reportObserver{}
		service := New(repo, nil, observer, nil)
		const rid = "00000000-0000-4000-8000-000000000001"
		require.NoError(t, service.ReportExecution(t.Context(), "backup", "token", protocol.RunReport{ID: rid, Action: protocol.RunHeartbeat}))
		require.NoError(t, service.ReportExecution(t.Context(), "backup", "token", protocol.RunReport{ID: rid, Action: protocol.RunProgress}))
		assert.Equal(t, []ReportKind{ReportHeartbeat, ReportProgress}, observer.reports)
	})

	t.Run("rejected persistence does not count report", func(t *testing.T) {
		t.Parallel()

		repo := &executionReportFixture{err: ErrUnauthorized}
		observer := &reportObserver{}
		require.ErrorIs(t, New(repo, nil, observer, nil).ReportExecution(t.Context(), "backup", "bad", protocol.RunReport{Action: protocol.RunFailure}), ErrUnauthorized)
		assert.Empty(t, observer.reports)
	})
}

// serviceDelegationFixture records a direct query without implementing unrelated operations.
type serviceDelegationFixture struct {
	Repository
	id  string
	err error
}

func (f *serviceDelegationFixture) Signal(_ context.Context, id string) (Record, error) {
	f.id = id
	return Record{ID: id}, f.err
}

func TestServiceDelegation(t *testing.T) {
	t.Parallel()

	t.Run("query forwards result and identifier", func(t *testing.T) {
		t.Parallel()

		repo := &serviceDelegationFixture{}
		var service Operations = New(repo, nil, nil, nil)
		record, err := service.Signal(t.Context(), "backup")
		require.NoError(t, err)
		assert.Equal(t, "backup", record.ID)
		assert.Equal(t, "backup", repo.id)
	})

	t.Run("query forwards storage error", func(t *testing.T) {
		t.Parallel()

		repo := &serviceDelegationFixture{err: ErrUnknown}
		_, err := New(repo, nil, nil, nil).Signal(t.Context(), "missing")
		require.ErrorIs(t, err, ErrUnknown)
	})

	t.Run("credential loader is not an application operation", func(t *testing.T) {
		t.Parallel()

		service := New(&serviceDelegationFixture{}, nil, nil, nil)
		_, exposed := any(service).(receiverTestLoader)
		assert.False(t, exposed)
	})
}
