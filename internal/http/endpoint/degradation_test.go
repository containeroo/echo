package endpoint

import (
	"net/url"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDegradationFromForm(t *testing.T) {
	t.Parallel()
	t.Run("optional fields remain disabled by default", func(t *testing.T) {
		t.Parallel()
		policy, err := degradationFromForm(url.Values{})
		require.NoError(t, err)
		assert.False(t, policy.Enabled())
	})
	t.Run("parses percentage, duration and streak", func(t *testing.T) {
		t.Parallel()
		policy, err := degradationFromForm(url.Values{"degradation_percent": {"50"}, "degradation_minimum": {"10s"}, "degradation_consecutive": {"2"}})
		require.NoError(t, err)
		assert.Equal(t, signal.DegradationPolicy{Percent: 50, Minimum: 10 * time.Second, Consecutive: 2}, policy)
	})
	t.Run("rejects fractional percentages", func(t *testing.T) {
		t.Parallel()
		_, err := degradationFromForm(url.Values{"degradation_percent": {"1.5"}})
		var field *signal.FieldError
		require.ErrorAs(t, err, &field)
		assert.Equal(t, "degradation_percent", field.Field)
	})
}
