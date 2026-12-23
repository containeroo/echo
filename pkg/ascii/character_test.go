package ascii

import (
	"strings"
	"testing"
)

func TestCharacterClasses(t *testing.T) {
	t.Parallel()

	t.Run("all byte values", func(t *testing.T) {
		t.Parallel()
		for i := range 256 {
			checkCharacterClasses(t, byte(i))
		}
	})

	t.Run("runes including non-ASCII letters and digits", func(t *testing.T) {
		t.Parallel()
		for i := range 256 {
			checkCharacterClasses(t, rune(i))
		}
		for _, c := range []rune{-1, '١', '９', 'Ω', '中', 'K', '🌍', '\uFFFD'} {
			checkCharacterClasses(t, c)
		}
	})

	t.Run("named character types", func(t *testing.T) {
		t.Parallel()
		type octet byte
		type codepoint rune
		checkCharacterClasses(t, octet('9'))
		checkCharacterClasses(t, codepoint('A'))
	})
}

// checkCharacterClasses checks ASCII classification across the supported character types.
func checkCharacterClasses[C character](t *testing.T, c C) {
	t.Helper()
	const lower = "abcdefghijklmnopqrstuvwxyz"
	const upper = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	const digits = "0123456789"
	const hex = digits + "abcdefABCDEF"

	check := func(name string, got bool, alphabet string) {
		t.Helper()
		want := strings.ContainsRune(alphabet, rune(c))
		if got != want {
			t.Errorf("%s(%U) = %t; want %t", name, rune(c), got, want)
		}
	}
	check("IsPrint", IsPrint(c), " !\"#$%&'()*+,-./"+digits+":;<=>?@"+upper+"[\\]^_`"+lower+"{|}~")
	check("IsDigit", IsDigit(c), digits)
	check("IsLower", IsLower(c), lower)
	check("IsUpper", IsUpper(c), upper)
	check("IsLetter", IsLetter(c), lower+upper)
	check("IsAlphanumeric", IsAlphanumeric(c), lower+upper+digits)
	check("IsLowerAlphanumeric", IsLowerAlphanumeric(c), lower+digits)
	check("IsUpperAlphanumeric", IsUpperAlphanumeric(c), upper+digits)
	check("IsLowerHexDigit", IsLowerHexDigit(c), digits+"abcdef")
	check("IsHexDigit", IsHexDigit(c), hex)
}

func TestAll(t *testing.T) {
	t.Parallel()

	t.Run("matches previous identifier allowlist for every byte", func(t *testing.T) {
		t.Parallel()
		const allowed = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_"
		for i := range 256 {
			value := "a" + string([]byte{byte(i)}) + "Z"
			want := strings.Trim(value, allowed) == ""
			if got := All(value, IsAlphanumeric[byte], "-_"); got != want {
				t.Errorf("All(%q) = %t; want %t", value, got, want)
			}
		}
	})

	t.Run("case and punctuation remain caller controlled", func(t *testing.T) {
		t.Parallel()
		if !All("echo-secret_1", IsLowerAlphanumeric[byte], "-_") {
			t.Fatal("valid secret name rejected")
		}
		if All("Echo-secret_1", IsLowerAlphanumeric[byte], "-_") || All("a/b", IsAlphanumeric[byte], "-_") {
			t.Fatal("unexpected uppercase letter or separator accepted")
		}
	})

	t.Run("empty input leaves length policy to the caller", func(t *testing.T) {
		t.Parallel()
		if !All("", IsDigit[byte], "") {
			t.Fatal("empty string rejected")
		}
	})

	t.Run("rejects non-ASCII even in the extra characters", func(t *testing.T) {
		t.Parallel()
		if All("aé", IsAlphanumeric[byte], "é") || All("a\xff", IsAlphanumeric[byte], "\xff") {
			t.Fatal("non-ASCII bytes accepted")
		}
	})
}
