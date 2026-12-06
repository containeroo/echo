package accounts

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidLocalPassword(t *testing.T) {
	t.Parallel()

	t.Run("ASCII minimum", func(t *testing.T) {
		t.Parallel()
		assert.True(t, validLocalPassword(strings.Repeat("a", 12)))
	})
	t.Run("Unicode minimum", func(t *testing.T) {
		t.Parallel()
		assert.True(t, validLocalPassword(strings.Repeat("é", 12)))
		assert.False(t, validLocalPassword(strings.Repeat("é", 11)))
	})
	t.Run("bcrypt byte limit", func(t *testing.T) {
		t.Parallel()
		assert.True(t, validLocalPassword(strings.Repeat("é", 36)))
		assert.False(t, validLocalPassword(strings.Repeat("é", 37)))
	})
	t.Run("whitespace", func(t *testing.T) {
		t.Parallel()
		assert.False(t, validLocalPassword(strings.Repeat(" ", 12)))
	})
	t.Run("invalid UTF-8", func(t *testing.T) {
		t.Parallel()
		assert.False(t, validLocalPassword("abcdefghijk\xff"))
	})
}

func TestValidUsername(t *testing.T) {
	t.Parallel()
	assert.True(t, ValidUsername("alice"))
	assert.False(t, ValidUsername("alice\x00"))
	assert.False(t, ValidUsername("alice\t"))
	assert.False(t, ValidUsername("alice\u0085bob"))
}
