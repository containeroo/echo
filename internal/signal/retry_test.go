package signal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRetryPolicy(t *testing.T) {
	t.Parallel()

	t.Run("caps exponential delay", func(t *testing.T) {
		t.Parallel()

		p := DefaultRetryPolicy()
		assert.Equal(t, 10*time.Second, p.Delay(1))
		assert.Equal(t, 20*time.Second, p.Delay(2))
		assert.Equal(t, 40*time.Second, p.Delay(3))
		assert.Equal(t, 5*time.Minute, p.Delay(100))
	})
}
