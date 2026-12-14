package signal

import "testing"

func TestIsCanonicalID(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		id    string
		valid bool
	}{
		{"canonical", "abcdef01-2345-6789-abcd-ef0123456789", true},
		{"zero", "00000000-0000-0000-0000-000000000000", true},
		{"uppercase", "ABCDEF01-2345-6789-ABCD-EF0123456789", false},
		{"bad hex", "abcdef0g-2345-6789-abcd-ef0123456789", false},
		{"misplaced hyphen", "abcdef0-12345-6789-abcd-ef0123456789", false},
		{"wrong separator", "abcdef01_2345-6789-abcd-ef0123456789", false},
		{"short", "abcdef01-2345-6789-abcd-ef012345678", false},
		{"alias", "nightly-backup", false},
		{"empty", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsCanonicalID(tc.id); got != tc.valid {
				t.Errorf("IsCanonicalID(%q) = %v; want %v", tc.id, got, tc.valid)
			}
		})
	}

	const canonical = "abcdef01-2345-6789-abcd-ef0123456789"
	for i := range len(canonical) {
		invalid := []byte(canonical)
		invalid[i] = 'g'
		if IsCanonicalID(string(invalid)) {
			t.Errorf("accepted invalid character at position %d", i)
		}
	}
}
