package endpoint

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/stretchr/testify/assert"
)

func TestIngestionOverload(t *testing.T) {
	t.Parallel()
	response := httptest.NewRecorder()
	writePingError(response, ingestion.ErrUnavailable)
	assert.Equal(t, http.StatusServiceUnavailable, response.Code)
	assert.Equal(t, "1", response.Header().Get("Retry-After"))
}
