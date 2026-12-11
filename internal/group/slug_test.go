package group

import (
	"strings"
	"testing"

	"github.com/containeroo/echo/internal/ascii"
	"github.com/stretchr/testify/assert"
)

// validSlug accepts only short lowercase URL identifiers with alphanumeric ends.
func validSlug(value string) bool {
	if len(value) == 0 || len(value) > MaxSlugLength {
		return false
	}
	if !ascii.IsLowerAlphanumeric(value[0]) || !ascii.IsLowerAlphanumeric(value[len(value)-1]) {
		return false
	}
	return ascii.All(value, ascii.IsLowerAlphanumeric[byte], "-")
}

func TestSlug(t *testing.T) {
	t.Parallel()
	t.Run("suggest readable name", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "home-infrastructure", SlugFromName(" Home Infrastructure! ", "group"))
		assert.Equal(t, "hq", SlugFromName("HQ", "group"))
		assert.Equal(t, "group", SlugFromName("🌍", "group"))
		assert.Equal(t, "a-b", SlugFromName("A / B", "group"))
	})
	t.Run("reject unsafe identifiers and UUIDs", func(t *testing.T) {
		t.Parallel()
		assert.False(t, validSlug(""))
		assert.False(t, validSlug("../hq"))
		assert.False(t, validSlug("HQ"))
		assert.False(t, validSlug("-hq"))
		assert.False(t, validSlug("hq-"))
		assert.False(t, validSlug("3bd0b52b-c198-425a-ba1c-3606c75d7e6e"))
		assert.True(t, validSlug("hq-2"))
		assert.True(t, validSlug("1"))
	})
	t.Run("collision suffix stays within limit", func(t *testing.T) {
		t.Parallel()
		base := SlugFromName(strings.Repeat("A", 128), "group")
		assert.Len(t, base, MaxSlugLength)
		next := SlugCandidate(base, 2)
		assert.Len(t, next, MaxSlugLength)
		assert.True(t, validSlug(next))
		assert.True(t, strings.HasSuffix(next, "-2"))
	})
	t.Run("collision removes separator left by truncation", func(t *testing.T) {
		t.Parallel()
		base := strings.Repeat("a", 29) + "-bc"
		assert.Equal(t, strings.Repeat("a", 29)+"-2", SlugCandidate(base, 2))
	})
	t.Run("reject unicode and malformed UTF-8", func(t *testing.T) {
		t.Parallel()
		assert.False(t, validSlug("cafÉ"))
		assert.False(t, validSlug("backup-١"))
		assert.False(t, validSlug("a\xffb"))
		assert.Equal(t, "a-b", SlugFromName("A🌍B", "signal"))
	})
}
