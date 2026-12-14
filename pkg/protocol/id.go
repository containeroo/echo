package protocol

import "uuid"

// NewRunID generates a fresh UUIDv7 for a correlated execution.
func NewRunID() string {
	return uuid.NewV7().String()
}

// ValidRunID reports whether id is a canonical lowercase UUID of any version.
func ValidRunID(id string) bool {
	if len(id) != 36 {
		return false
	}
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}

// validOptionalRunID accepts an omitted ID or a standard hyphenated UUID, including uppercase.
func validOptionalRunID(id string) bool {
	if id == "" {
		return true
	}

	if len(id) != 36 {
		return false
	}

	_, err := uuid.Parse(id)
	return err == nil
}
