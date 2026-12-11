package endpoint

import (
	"encoding/json"
	"testing"

	"github.com/containeroo/echo/internal/secret"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSecretView(t *testing.T) {
	t.Parallel()

	t.Run("exposes metadata only", func(t *testing.T) {
		t.Parallel()

		encoded, err := json.Marshal(secretView(secret.Entry{
			Name:      "token",
			Source:    secret.Encrypted,
			UsedBy:    2,
			Receivers: []secret.ReceiverReference{{ID: "receiver-id", Name: "Ops"}},
		}))
		require.NoError(t, err)
		assert.JSONEq(t, `{"name":"token","source":"encrypted","used_by":2}`, string(encoded))
	})
}

func TestSecretViews(t *testing.T) {
	t.Parallel()

	t.Run("empty metadata is encoded as an array", func(t *testing.T) {
		t.Parallel()

		encoded, err := json.Marshal(secretViews(nil))
		require.NoError(t, err)
		assert.JSONEq(t, `[]`, string(encoded))
	})

	t.Run("preserves order and excludes receiver references", func(t *testing.T) {
		t.Parallel()

		entries := []secret.Entry{
			{
				Name:      "first",
				Source:    secret.Environment,
				UsedBy:    1,
				Receivers: []secret.ReceiverReference{{ID: "receiver-id", Name: "Ops"}},
			},
			{Name: "second", Source: secret.File},
		}
		encoded, err := json.Marshal(secretViews(entries))
		require.NoError(t, err)
		assert.JSONEq(t, `[{"name":"first","source":"env","used_by":1},{"name":"second","source":"file","used_by":0}]`, string(encoded))
	})
}
