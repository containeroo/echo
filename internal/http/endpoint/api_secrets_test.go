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
