package status

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSettings(t *testing.T) {
	t.Parallel()

	t.Run("revocation needs no label", func(t *testing.T) {
		t.Parallel()
		assert.True(t, Settings{Visibility: Private}.Valid())
	})

	t.Run("publication needs an explicit label", func(t *testing.T) {
		t.Parallel()
		settings := Settings{Visibility: Unlisted}
		assert.False(t, settings.Valid())
		settings.Label = " \t "
		assert.False(t, settings.Valid())
		settings.Label = "backup\njob"
		assert.False(t, settings.Valid())
		settings.Label = strings.Repeat("é", 48)
		assert.True(t, settings.Valid())
		settings.Label += "x"
		assert.False(t, settings.Valid())
	})

	t.Run("unknown visibility fails closed", func(t *testing.T) {
		t.Parallel()
		assert.False(t, Settings{Label: "Backup"}.Valid())
		assert.False(t, Settings{Visibility: "open", Label: "Backup"}.Valid())
	})
}
