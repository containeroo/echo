package frontend

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChangeSignalPauseRejectsReusedSlug(t *testing.T) {
	t.Parallel()

	pages, err := NewPages(testPagesConfig(t, "", slog.Default(), ""))
	require.NoError(t, err)
	request := httptest.NewRequest(http.MethodPost, "/groups/infra/signals/backup/pause", nil)
	request.SetPathValue("id", "backup")
	request.Header.Set("X-Echo-Signal-ID", "previous-id")
	request.Header.Set("X-Echo-Form", "1")
	request.Header.Set("Accept", "application/json")
	response := httptest.NewRecorder()
	changeSignalPause(response, request, pathFixture{}, pages, func(string) error {
		t.Fatal("modified a replacement signal")
		return nil
	})
	assert.Equal(t, http.StatusNotFound, response.Code)
}
