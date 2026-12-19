package protocol

import (
	"errors"

	"github.com/containeroo/echo/pkg/ascii"
)

var (
	// ErrInvalidPingToken indicates that ping-token must contain 32–256 URL-safe ASCII characters.
	ErrInvalidPingToken = errors.New("ping-token must contain 32–256 URL-safe ASCII characters")
)

const (
	// MinTokenLength bounds supplied signal credentials from below.
	MinTokenLength = 32
	// MaxTokenLength bounds supplied signal credentials from above.
	MaxTokenLength = 256
)

// ValidToken reports whether a nonempty credential has Echo's URL-safe token syntax.
func ValidToken(token string) bool {
	return len(token) >= MinTokenLength &&
		len(token) <= MaxTokenLength &&
		ascii.All(token, ascii.IsAlphanumeric[byte], "-_")
}

// ValidatePingToken accepts an omitted token for unsecured signals or a valid token.
func ValidatePingToken(token string) error {
	if token == "" || ValidToken(token) {
		return nil
	}
	return ErrInvalidPingToken
}
