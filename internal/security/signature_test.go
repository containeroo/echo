package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSignature(t *testing.T) {
	t.Parallel()

	t.Run("matches independent HMAC and binds method target and body", func(t *testing.T) {
		t.Parallel()

		key, timestamp, method, target := "test-key", "1700000000", "PATCH", "/hook?a=1"
		body := []byte("{\"status\":\"missing\"}\n")
		mac := hmac.New(sha256.New, []byte(key))
		_, err := mac.Write([]byte(timestamp + "\n" + method + "\n" + target + "\n"))
		require.NoError(t, err)

		_, err = mac.Write(body)
		require.NoError(t, err)

		want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		actual := Signature(
			key,
			timestamp,
			method,
			target,
			body,
		)
		assert.Equal(t, want, actual)

		actual2 := Signature(
			key,
			timestamp,
			"POST",
			target,
			body,
		)
		assert.NotEqual(t, want, actual2)

		actual3 := Signature(
			key,
			timestamp,
			method,
			"/other",
			body,
		)
		assert.NotEqual(t, want, actual3)

		actual4 := Signature(
			key,
			timestamp,
			method,
			target,
			[]byte("changed"),
		)
		assert.NotEqual(t, want, actual4)
	})
}
