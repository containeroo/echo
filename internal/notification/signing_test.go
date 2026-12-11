package notification

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSigningTransport(t *testing.T) {
	t.Parallel()

	t.Run("GET", func(t *testing.T) {
		t.Parallel()

		checkSigningTransport(t, http.MethodGet)
	})

	t.Run("POST", func(t *testing.T) {
		t.Parallel()

		checkSigningTransport(t, http.MethodPost)
	})

	t.Run("PATCH", func(t *testing.T) {
		t.Parallel()

		checkSigningTransport(t, http.MethodPatch)
	})
}

// checkSigningTransport verifies the outgoing signature and body for one HTTP method.
func checkSigningTransport(t *testing.T, method string) {
	t.Helper()

	const key = "test-signing-key-0123456789abcdef"
	const body = `{"status":"missing"}`
	result := make(chan bool, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		stamp := r.Header.Get("X-Echo-Timestamp")
		mac := hmac.New(sha256.New, []byte(key))
		_, _ = mac.Write([]byte(stamp + "\n" + method + "\n" + "/webhook?path=a%2Fb" + "\n" + body))
		expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		result <- err == nil && string(raw) == body && stamp != "" && hmac.Equal(
			[]byte(expected),
			[]byte(r.Header.Get("X-Echo-Signature")),
		)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := &http.Client{Transport: signingTransport{next: http.DefaultTransport, key: key}}
	request, err := http.NewRequest(method, server.URL+"/webhook?path=a%2Fb", strings.NewReader(body))
	require.NoError(t, err)

	request.Header.Set("X-Echo-Signature", "untrusted")
	response, err := client.Do(request)
	require.NoError(t, err)

	_ = response.Body.Close()

	assert.True(t, <-result)
}
