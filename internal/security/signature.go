package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
)

const (
	// TimestampHeader identifies the Unix timestamp of a signed webhook attempt.
	TimestampHeader = "X-Echo-Timestamp"
	// SignatureHeader carries the versioned HMAC-SHA256 signature.
	SignatureHeader = "X-Echo-Signature"
)

// Signature authenticates the timestamp, method, request target and exact body bytes.
func Signature(key, timestamp, method, target string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = io.WriteString(mac, timestamp+"\n"+method+"\n"+target+"\n")
	_, _ = mac.Write(body)

	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}
