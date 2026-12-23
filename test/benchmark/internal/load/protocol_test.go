package load

import (
	"testing"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/stretchr/testify/require"
)

func TestSessionRequestValidateConcurrency(t *testing.T) {
	t.Parallel()

	urls := [][]string{{"http://localhost/ping/test"}}

	t.Run("32k clients", func(t *testing.T) {
		t.Parallel()
		r := sessionRequest{URLs: urls, Concurrency: 32_768}
		require.NoError(t, r.validate())
	})

	t.Run("maximum", func(t *testing.T) {
		t.Parallel()
		r := sessionRequest{URLs: urls, Concurrency: config.MaxConcurrency}
		require.NoError(t, r.validate())
	})

	t.Run("above maximum", func(t *testing.T) {
		t.Parallel()
		r := sessionRequest{URLs: urls, Concurrency: config.MaxConcurrency + 1}
		require.Error(t, r.validate())
	})

	t.Run("zero", func(t *testing.T) {
		t.Parallel()
		r := sessionRequest{URLs: urls, Concurrency: 0}
		require.Error(t, r.validate())
	})
}
