package bootstrap

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadNotificationPresets(t *testing.T) {
	t.Parallel()

	t.Run("embedded defaults compile", func(t *testing.T) {
		t.Parallel()

		catalog, err := loadNotificationPresets(nil)
		require.NoError(t, err)
		assert.NotEmpty(t, catalog)
	})

	t.Run("malformed custom preset fails startup", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		dir := filepath.Join(root, "webhook", "broken")
		require.NoError(t, os.MkdirAll(dir, 0700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "preset.yaml"), []byte("name: ["), 0600))
		_, err := loadNotificationPresets([]string{root})
		require.ErrorContains(t, err, "load notification templates")
	})
}
