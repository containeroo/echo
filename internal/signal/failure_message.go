package signal

import (
	"errors"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxFailureMessageBytes bounds the diagnostic body of a failed execution report.
	MaxFailureMessageBytes = 2048
)

// ErrFailureMessageTooLarge indicates that a diagnostic exceeds the accepted byte limit.
var ErrFailureMessageTooLarge = errors.New("failure message too large")

// ErrInvalidFailureMessage indicates that a diagnostic is not valid plain text.
var ErrInvalidFailureMessage = errors.New("invalid failure message")

// ValidateFailureMessage accepts bounded UTF-8 text without binary or terminal control characters.
func ValidateFailureMessage(message string) error {
	if len(message) > MaxFailureMessageBytes {
		return ErrFailureMessageTooLarge
	}
	if !utf8.ValidString(message) {
		return ErrInvalidFailureMessage
	}
	for _, r := range message {
		if forbiddenFailureCharacter(r) {
			return ErrInvalidFailureMessage
		}
	}
	return nil
}

// forbiddenFailureCharacter rejects control characters except ordinary text whitespace.
func forbiddenFailureCharacter(r rune) bool {
	return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
}
