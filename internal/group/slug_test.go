package group

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSlug(t *testing.T) {
	t.Parallel()
	t.Run("suggest readable name", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "home-infrastructure", SuggestSlug(" Home Infrastructure! "))
		assert.Equal(t, "hq", SuggestSlug("HQ"))
		assert.Equal(t, "group", SuggestSlug("🌍"))
		assert.Equal(t, "a-b", SuggestSlug("A / B"))
	})
	t.Run("reject unsafe identifiers and UUIDs", func(t *testing.T) {
		t.Parallel()
		assert.False(t, ValidSlug(""))
		assert.False(t, ValidSlug("../hq"))
		assert.False(t, ValidSlug("HQ"))
		assert.False(t, ValidSlug("-hq"))
		assert.False(t, ValidSlug("hq-"))
		assert.False(t, ValidSlug("3bd0b52b-c198-425a-ba1c-3606c75d7e6e"))
		assert.True(t, ValidSlug("hq-2"))
		assert.True(t, ValidSlug("1"))
	})
	t.Run("collision suffix stays within limit", func(t *testing.T) {
		t.Parallel()
		base := SuggestSlug(strings.Repeat("A", 128))
		assert.Len(t, base, MaxSlugLength)
		next := SlugCandidate(base, 2)
		assert.Len(t, next, MaxSlugLength)
		assert.True(t, ValidSlug(next))
		assert.True(t, strings.HasSuffix(next, "-2"))
	})
	t.Run("collision removes separator left by truncation", func(t *testing.T) {
		t.Parallel()
		base := strings.Repeat("a", 29) + "-bc"
		assert.Equal(t, strings.Repeat("a", 29)+"-2", SlugCandidate(base, 2))
	})
	t.Run("reject unicode and malformed UTF-8", func(t *testing.T) {
		t.Parallel()
		assert.False(t, ValidSlug("cafÉ"))
		assert.False(t, ValidSlug("backup-١"))
		assert.False(t, ValidSlug("a\xffb"))
		assert.Equal(t, "a-b", SlugFromName("A🌍B", "signal"))
	})
}
