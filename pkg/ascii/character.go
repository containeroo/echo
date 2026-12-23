// Package ascii classifies ASCII characters in byte and rune input.
package ascii

import "strings"

// character permits bytes, runes and named types with either underlying type.
type character interface {
	~byte | ~rune
}

// IsPrint accepts space through tilde, excluding ASCII control characters.
func IsPrint[C character](c C) bool { return c >= ' ' && c <= '~' }

// IsDigit reports whether c is an ASCII decimal digit.
func IsDigit[C character](c C) bool { return c >= '0' && c <= '9' }

// IsLower reports whether c is a lowercase ASCII letter.
func IsLower[C character](c C) bool { return c >= 'a' && c <= 'z' }

// IsUpper reports whether c is an uppercase ASCII letter.
func IsUpper[C character](c C) bool { return c >= 'A' && c <= 'Z' }

// IsLetter reports whether c is an ASCII letter.
func IsLetter[C character](c C) bool { return IsLower(c) || IsUpper(c) }

// IsAlphanumeric reports whether c is an ASCII letter or decimal digit.
func IsAlphanumeric[C character](c C) bool { return IsLetter(c) || IsDigit(c) }

// IsLowerAlphanumeric reports whether c is a lowercase ASCII letter or decimal digit.
func IsLowerAlphanumeric[C character](c C) bool { return IsLower(c) || IsDigit(c) }

// IsUpperAlphanumeric reports whether c is an uppercase ASCII letter or decimal digit.
func IsUpperAlphanumeric[C character](c C) bool { return IsUpper(c) || IsDigit(c) }

// IsLowerHexDigit reports whether c is an ASCII decimal digit or lowercase hexadecimal letter.
func IsLowerHexDigit[C character](c C) bool {
	return IsDigit(c) || c >= 'a' && c <= 'f'
}

// IsHexDigit reports whether c is an ASCII hexadecimal digit.
func IsHexDigit[C character](c C) bool {
	return IsLowerHexDigit(c) || c >= 'A' && c <= 'F'
}

// All accepts strings containing only matching ASCII bytes or explicitly allowed extra characters; empty strings pass.
func All(value string, accept func(byte) bool, extra string) bool {
	for i := range len(value) {
		c := value[i]
		if c > 127 || (!accept(c) && strings.IndexByte(extra, c) < 0) {
			return false
		}
	}
	return true
}
