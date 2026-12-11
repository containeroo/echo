package signal

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPauseRequest(t *testing.T) {
	t.Parallel()

	t.Run("manual", func(t *testing.T) {
		t.Parallel()

		assert.NoError(t, (PauseRequest{Mode: PauseManual}).Validate())
	})
	t.Run("next ping", func(t *testing.T) {
		t.Parallel()

		assert.NoError(t, (PauseRequest{Mode: PauseUntilPing}).Validate())
	})
	t.Run("timed", func(t *testing.T) {
		t.Parallel()

		assert.NoError(t, (PauseRequest{Mode: PauseTimed, Duration: time.Hour}).Validate())
		assert.ErrorIs(t, (PauseRequest{Mode: PauseTimed}).Validate(), ErrInvalid)
		assert.ErrorIs(t, (PauseRequest{Mode: PauseTimed, Duration: MaxPauseDuration + time.Second}).Validate(), ErrInvalid)
	})
	t.Run("invalid mode or unrelated duration", func(t *testing.T) {
		t.Parallel()

		assert.ErrorIs(t, (PauseRequest{}).Validate(), ErrInvalid)
		assert.ErrorIs(t, (PauseRequest{Mode: PauseManual, Duration: time.Hour}).Validate(), ErrInvalid)
	})
}

// pauseRepositoryFixture records authorized pause mutations.
type pauseRepositoryFixture struct {
	// Repository supplies the operations outside this fixture.
	Repository
	// id records the resource identifier passed to the repository.
	id string
	// request captures the requested pause settings.
	request PauseRequest
	// calls tracks calls made by the code under test.
	calls int
	// err carries the operation's error for assertions.
	err error
}

// PauseSignal records the signal and requested pause settings.
func (f *pauseRepositoryFixture) PauseSignal(_ context.Context, id string, request PauseRequest) error {
	f.id, f.request = id, request
	f.calls++
	return f.err
}

// ResumeSignal records the signal whose monitoring should resume.
func (f *pauseRepositoryFixture) ResumeSignal(_ context.Context, id string) error {
	f.id = id
	f.calls++
	return f.err
}
func TestPauseSignal(t *testing.T) {
	t.Parallel()
	t.Run("invalid identifier never reaches persistence", func(t *testing.T) {
		t.Parallel()
		f := &pauseRepositoryFixture{}
		assert.ErrorIs(t, New(f, nil, nil, nil).PauseSignal(t.Context(), "invalid/id", PauseRequest{Mode: PauseManual}), ErrInvalid)
		assert.Zero(t, f.calls)
	})
	t.Run("invalid timed pause never reaches persistence", func(t *testing.T) {
		t.Parallel()
		f := &pauseRepositoryFixture{}
		assert.ErrorIs(t, New(f, nil, nil, nil).PauseSignal(t.Context(), "backup", PauseRequest{Mode: PauseTimed}), ErrInvalid)
		assert.Zero(t, f.calls)
	})
	t.Run("valid pause forwards duration and identifier", func(t *testing.T) {
		t.Parallel()
		f := &pauseRepositoryFixture{}
		request := PauseRequest{Mode: PauseTimed, Duration: time.Hour}
		require.NoError(t, New(f, nil, nil, nil).PauseSignal(t.Context(), "backup", request))
		assert.Equal(t, "backup", f.id)
		assert.Equal(t, request, f.request)
		assert.Equal(t, 1, f.calls)
	})
}
func TestResumeSignal(t *testing.T) {
	t.Parallel()
	t.Run("invalid identifier never reaches persistence", func(t *testing.T) {
		t.Parallel()
		f := &pauseRepositoryFixture{}
		assert.ErrorIs(t, New(f, nil, nil, nil).ResumeSignal(t.Context(), ""), ErrInvalid)
		assert.Zero(t, f.calls)
	})
	t.Run("preserves repository error", func(t *testing.T) {
		t.Parallel()
		f := &pauseRepositoryFixture{err: ErrUnknown}
		assert.ErrorIs(t, New(f, nil, nil, nil).ResumeSignal(t.Context(), "backup"), ErrUnknown)
		assert.Equal(t, "backup", f.id)
		assert.Equal(t, 1, f.calls)
	})
}
