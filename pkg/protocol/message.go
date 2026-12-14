package protocol

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxMessageBytes bounds the plain-text body of an execution report.
	MaxMessageBytes = 2048
)

// ErrMessageTooLarge indicates that a diagnostic exceeds the accepted byte limit.
var ErrMessageTooLarge = fmt.Errorf("report message exceeds %d bytes", MaxMessageBytes)

// ErrInvalidMessage indicates that a diagnostic is not valid plain text.
var ErrInvalidMessage = errors.New("invalid report message")

// ValidateMessage accepts bounded UTF-8 text without binary or terminal control characters.
func ValidateMessage(message string) error {
	if len(message) > MaxMessageBytes {
		return ErrMessageTooLarge
	}

	if !utf8.ValidString(message) {
		return fmt.Errorf("%w: must be valid UTF-8", ErrInvalidMessage)
	}

	for _, r := range message {
		if forbiddenMessageCharacter(r) {
			return fmt.Errorf("%w: contains control characters", ErrInvalidMessage)
		}
	}

	return nil
}

// forbiddenMessageCharacter rejects control characters except ordinary text whitespace.
func forbiddenMessageCharacter(r rune) bool {
	return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
}

// CleanMessage returns the bounded UTF-8 tail of captured output without disallowed controls.
func CleanMessage(message string) string {
	if len(message) > MaxMessageBytes {
		message = message[len(message)-MaxMessageBytes:]
	}

	var out strings.Builder
	for _, r := range strings.ToValidUTF8(message, "") {
		if !forbiddenMessageCharacter(r) {
			out.WriteRune(r)
		}
	}

	return strings.TrimSpace(out.String())
}
