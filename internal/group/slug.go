package group

import (
	"strconv"
	"strings"
)

// MaxSlugLength keeps slugs short and disjoint from 36-character UUIDs.
const MaxSlugLength = 32

// slugCharacter reports whether a byte is a lowercase ASCII letter or digit.
func slugCharacter(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' }

// ValidSlug accepts only short lowercase URL identifiers with alphanumeric ends.
func ValidSlug(value string) bool {
	if len(value) == 0 || len(value) > MaxSlugLength || !slugCharacter(value[0]) || !slugCharacter(value[len(value)-1]) {
		return false
	}
	for i := range len(value) {
		if !slugCharacter(value[i]) && value[i] != '-' {
			return false
		}
	}
	return true
}

// SuggestSlug converts an arbitrary group name to an ASCII route identifier.
func SuggestSlug(name string) string {
	return SlugFromName(name, "group")
}

// SlugFromName normalizes a name and uses a resource-specific fallback.
func SlugFromName(name, fallback string) string {
	var b strings.Builder
	for i := range len(name) {
		c := name[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if slugCharacter(c) {
			b.WriteByte(c)
			continue
		}
		if b.Len() != 0 && b.String()[b.Len()-1] != '-' {
			b.WriteByte('-')
		}
	}
	slug := b.String()
	if len(slug) > MaxSlugLength {
		slug = slug[:MaxSlugLength]
	}
	slug = strings.Trim(slug, "-")
	if slug == "" {
		return fallback
	}
	return slug
}

// SlugCandidate appends a collision suffix without exceeding the slug limit.
func SlugCandidate(base string, number int) string {
	if number <= 1 {
		return base
	}
	suffix := "-" + strconv.Itoa(number)
	return strings.TrimRight(base[:min(len(base), MaxSlugLength-len(suffix))], "-") + suffix
}

// PathIdentifier returns the browser slug, falling back to the immutable ID.
func (g Group) PathIdentifier() string {
	if g.Slug != "" {
		return g.Slug
	}
	return g.ID
}
