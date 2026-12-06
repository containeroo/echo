package icon

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/containeroo/echo/icons"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalog(t *testing.T) {
	t.Parallel()
	catalog, err := Load("")
	require.NoError(t, err)

	t.Run("loads embedded artwork with derived names", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "Ntfy", catalog.Label("ntfy"))
		assert.Equal(t, "Microsoft Teams", catalog.Label("microsoft-teams"))
		for _, entry := range catalog.Icons() {
			data, err := fs.ReadFile(icons.Assets, entry.ID+".svg")
			require.NoError(t, err)
			stored, ok := catalog.Image(entry.ID)
			require.True(t, ok)
			assert.Equal(t, data, stored)
		}
	})

	t.Run("returns independent copies", func(t *testing.T) {
		t.Parallel()
		entries := catalog.Icons()
		require.NotEmpty(t, entries)
		entries[0].ID = "changed"
		assert.NotEqual(t, "changed", catalog.Icons()[0].ID)
		data, ok := catalog.Image("mail")
		require.True(t, ok)
		data[0] = '!'
		original, _ := catalog.Image("mail")
		assert.NotEqual(t, data, original)
	})

	t.Run("unknown identifiers are not installed", func(t *testing.T) {
		t.Parallel()
		assert.False(t, catalog.Contains("../assets/echo"))
		assert.False(t, catalog.Contains("custom"))
		assert.Empty(t, catalog.Label("unknown"))
	})
}

func TestAdditionalIcons(t *testing.T) {
	t.Parallel()
	t.Run("preserves additional artwork", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		data := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><style>circle { fill: red }</style><circle r="5"/></svg>`)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "my-service.svg"), data, 0600))
		catalog, err := Load(dir)
		require.NoError(t, err)
		assert.Equal(t, "My Service", catalog.Label("my-service"))
		stored, ok := catalog.Image("my-service")
		require.True(t, ok)
		assert.Equal(t, data, stored)
	})

	t.Run("rejects duplicates and malformed artwork", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		name := filepath.Join(dir, "slack.svg")
		require.NoError(t, os.WriteFile(name, []byte(`<svg/>`), 0600))
		_, err := Load(dir)
		require.ErrorContains(t, err, "duplicate icon")
		require.NoError(t, os.Remove(name))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "broken.svg"), []byte(`<svg>`), 0600))
		_, err = Load(dir)
		require.Error(t, err)
	})
}
