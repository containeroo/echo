package response

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInternalServerError(t *testing.T) {
	t.Parallel()

	w := httptest.NewRecorder()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	InternalServerError(logger, w, errors.New("private backend failure"))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	var body problemResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Contains(t, body.Error, "Reference: ")
	assert.NotContains(t, w.Body.String(), "private backend failure")
	assert.NotNil(t, body.Problems)
}
