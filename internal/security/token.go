// Package security generates, validates and verifies Echo credentials.
package security

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"strings"
)

const (
	// secretBytes is the entropy of an automatically generated credential.
	secretBytes = 32
	// minSecretLength bounds custom credentials from below.
	minSecretLength = 32
	// maxSecretLength bounds custom credentials from above.
	maxSecretLength = 256
)

// Generate returns a cryptographically random URL-safe credential.
func Generate() (string, error) {
	var raw [secretBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// ValidSecret accepts bounded URL-safe credentials without whitespace.
func ValidSecret(value string) bool {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_"
	return len(value) >= minSecretLength &&
		len(value) <= maxSecretLength &&
		strings.Trim(value, alphabet) == ""
}

// Digest hashes a signal token without retaining its plaintext.
func Digest(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// Matches verifies a token against its stored digest in constant time.
func Matches(digest []byte, token string) bool {
	return len(digest) == 0 || // an absent digest represents a deliberately unsecured signal
		(token != "" && subtle.ConstantTimeCompare(digest, Digest(token)) == 1)
}

// Bearer extracts a single unambiguous Authorization bearer credential.
func Bearer(headers []string) string {
	if len(headers) != 1 {
		return ""
	}

	scheme, token, ok := strings.Cut(headers[0], " ")
	if !ok || !validBearer(scheme, token) {
		return ""
	}

	return token
}

// validBearer checks the authorization scheme and URL-safe credential syntax.
func validBearer(scheme, token string) bool {
	return strings.EqualFold(scheme, "Bearer") && ValidSecret(token)
}
