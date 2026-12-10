package response

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProblem(t *testing.T) {
	t.Parallel()

	t.Run("encodes field diagnostics", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		Problem(w, http.StatusBadRequest, "Invalid input", map[string]string{"name": "Required"})
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Header().Get("Content-Type"), "application/json")
		var body problemResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		assert.Equal(t, "Invalid input", body.Error)
		assert.Equal(t, map[string]string{"name": "Required"}, body.Problems)
	})

	t.Run("nil fields are an empty object rather than null", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		Problem(w, http.StatusForbidden, "Denied", nil)
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.JSONEq(t, `{"error":"Denied","problems":{}}`, w.Body.String())
	})
}
