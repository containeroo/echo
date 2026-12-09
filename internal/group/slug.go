package group

import (
	"strconv"
	"strings"

	"github.com/containeroo/echo/internal/ascii"
)

// MaxSlugLength keeps slugs short and disjoint from 36-character UUIDs.
const MaxSlugLength = 32

// ValidSlug accepts only short lowercase URL identifiers with alphanumeric ends.
func ValidSlug(value string) bool {
	if len(value) == 0 || len(value) > MaxSlugLength {
		return false
	}
	if !ascii.IsLowerAlphanumeric(value[0]) || !ascii.IsLowerAlphanumeric(value[len(value)-1]) {
		return false
	}
	return ascii.All(value, ascii.IsLowerAlphanumeric[byte], "-")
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
		if ascii.IsUpper(c) {
			c += 'a' - 'A'
		}
		if ascii.IsLowerAlphanumeric(c) {
			b.WriteByte(c)
			continue
		}
		// Replace each sequence of unsupported bytes with a single separator, without a leading hyphen.
		if b.Len() != 0 && b.String()[b.Len()-1] != '-' {
			b.WriteByte('-')
		}
	}
	slug := b.String()
	if len(slug) > MaxSlugLength {
		slug = slug[:MaxSlugLength]
	}
	// Truncation may leave a separator at the end of the slug.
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
	// Reserve room for the suffix, then remove any trailing separator left by truncation.
	prefixLength := min(len(base), MaxSlugLength-len(suffix))
	return strings.TrimRight(base[:prefixLength], "-") + suffix
}

// PathIdentifier returns the browser slug, falling back to the immutable ID.
func (g Group) PathIdentifier() string {
	if g.Slug != "" {
		return g.Slug
	}
	return g.ID
}
