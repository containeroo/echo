package signal

import "uuid"

// IsCanonicalID reports whether id uses the canonical lowercase UUID form of a signal ID.
func IsCanonicalID(id string) bool {
	_, ok := ParseCanonicalID(id)
	return ok
}

// ParseCanonicalID rejects alternate UUID spellings so aliases retain their exact identity.
func ParseCanonicalID(address string) (uuid.UUID, bool) {
	if len(address) != 36 {
		return uuid.UUID{}, false
	}
	id, err := uuid.Parse(address)
	if err != nil {
		return uuid.UUID{}, false
	}

	// uuid.Parse also accepts uppercase digits. Compare against the canonical encoding.
	var buf [36]byte
	canonical, err := id.AppendText(buf[:0])
	return id, err == nil && string(canonical) == address
}
