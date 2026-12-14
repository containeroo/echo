package signal

import "github.com/containeroo/echo/internal/ascii"

// IsCanonicalID reports whether id uses the canonical lowercase UUID form of a signal ID.
// It checks syntax only; it does not check whether the signal exists.
func IsCanonicalID(id string) bool {
	if len(id) != 36 {
		return false
	}
	if id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' {
		return false
	}

	// UUID groups have 8, 4, 4, 4 and 12 lowercase hexadecimal digits.
	parts := [5]string{id[:8], id[9:13], id[14:18], id[19:23], id[24:]}
	for _, part := range parts {
		for i := range len(part) {
			if !ascii.IsLowerHexDigit(part[i]) {
				return false
			}
		}
	}

	return true
}
