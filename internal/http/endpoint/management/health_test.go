package management

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestReady(t *testing.T) {
	t.Parallel()

	t.Run("available role returns no content", func(t *testing.T) {
		t.Parallel()
		w := httptest.NewRecorder()
		Ready(func(context.Context) error { return nil })(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("unavailable role returns generic error", func(t *testing.T) {
		t.Parallel()
		w := httptest.NewRecorder()
		Ready(func(context.Context) error { return errors.New("private scheduler detail") })(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		assert.Equal(t, http.StatusServiceUnavailable, w.Code)
		assert.Equal(t, "Service unavailable.\n", w.Body.String())
	})
}
