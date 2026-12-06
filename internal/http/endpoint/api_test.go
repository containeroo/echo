package endpoint

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAPIInput(t *testing.T) {
	t.Parallel()

	t.Run("unknown JSON field rejected", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest("POST", "/api/v1/groups", strings.NewReader(`{"name":"hq","admin":true}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		var i groupInput

		assert.False(t, apiDecode(w, r, &i))
		assert.Equal(t, 400, w.Code)
	})

	t.Run("trailing document rejected", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest("POST", "/api/v1/groups", strings.NewReader(`{"name":"hq"}{}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		var i groupInput

		assert.False(t, apiDecode(w, r, &i))
		assert.Equal(t, 400, w.Code)
	})
}
