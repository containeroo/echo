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

	t.Run("null is not an object", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest("POST", "/api/v1/groups", strings.NewReader(`null`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		i := groupInput{Name: "unchanged"}
		assert.False(t, apiDecode(w, r, &i))
		assert.Equal(t, 400, w.Code)
		assert.Equal(t, "unchanged", i.Name)
	})

	t.Run("trailing document does not modify the destination", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest("POST", "/api/v1/groups", strings.NewReader(`{"name":"new"}{}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		i := groupInput{Name: "unchanged"}
		assert.False(t, apiDecode(w, r, &i))
		assert.Equal(t, "unchanged", i.Name)
	})

	t.Run("valid object populates the destination", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest("POST", "/api/v1/groups", strings.NewReader(`{"name":"hq"}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		var i groupInput
		assert.True(t, apiDecode(w, r, &i))
		assert.Equal(t, "hq", i.Name)
	})
}
