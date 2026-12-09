package signal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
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
