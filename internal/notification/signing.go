package notification

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/containeroo/echo/internal/security"
)

// signingTransport authenticates the final request produced by Notifykit.
type signingTransport struct {
	// next sends the signed request through Notifykit's normal transport.
	next http.RoundTripper
	// key is the receiver-specific secret used only for HMAC.
	key string
}

// RoundTrip signs the actual body and request target immediately before delivery.
func (s signingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	request := r.Clone(r.Context())
	var body []byte
	if r.Body != nil && r.Body != http.NoBody {
		var err error
		body, err = io.ReadAll(r.Body)
		_ = r.Body.Close()
		if err != nil {
			return nil, err
		}
		request.Body = io.NopCloser(bytes.NewReader(body)) // restore the consumed body so the signed bytes are sent unchanged
	}

	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	request.Header.Set(security.TimestampHeader, timestamp)
	request.Header.Set(security.SignatureHeader, security.Signature(s.key, timestamp, request.Method, request.URL.RequestURI(), body))

	return s.next.RoundTrip(request)
}
