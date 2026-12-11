package signal

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// executionReportFixture records reports forwarded to the signal repository.
type executionReportFixture struct {
	// Repository supplies the operations outside this fixture.
	Repository
	// report captures the execution report sent by the service.
	report RunReport
	// address records the signal address used for the report.
	address string
	// token captures the credential supplied with the execution report.
	token string
	// err carries the operation's error for assertions.
	err error
	// calls tracks calls made by the code under test.
	calls int
}

// ReportExecution captures the address, credential and execution report.
func (f *executionReportFixture) ReportExecution(_ context.Context, address, token string, report RunReport) error {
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
		require.ErrorIs(t, service.ReportExecution(t.Context(), "backup", "token", RunReport{Action: "unknown"}), ErrInvalidRun)
		assert.Zero(t, repo.calls)
		assert.Empty(t, observer.reports)
	})

	t.Run("accepted reports count the correct kinds", func(t *testing.T) {
		t.Parallel()

		repo := &executionReportFixture{}
		observer := &reportObserver{}
		service := New(repo, nil, observer, nil)
		require.NoError(t, service.ReportExecution(t.Context(), "backup", "token", RunReport{Action: RunStart}))
		require.NoError(t, service.ReportExecution(t.Context(), "backup", "token", RunReport{Action: RunSuccess}))
		failure := RunReport{Action: RunFailure, FailureMessage: "Disk full"}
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
		require.NoError(t, service.ReportExecution(t.Context(), "backup", "token", RunReport{ID: rid, Action: RunHeartbeat}))
		require.NoError(t, service.ReportExecution(t.Context(), "backup", "token", RunReport{ID: rid, Action: RunProgress}))
		assert.Equal(t, []ReportKind{ReportHeartbeat, ReportProgress}, observer.reports)
	})

	t.Run("rejected persistence does not count report", func(t *testing.T) {
		t.Parallel()

		repo := &executionReportFixture{err: ErrUnauthorized}
		observer := &reportObserver{}
		require.ErrorIs(t, New(repo, nil, observer, nil).ReportExecution(t.Context(), "backup", "bad", RunReport{Action: RunFailure}), ErrUnauthorized)
		assert.Empty(t, observer.reports)
	})
}
