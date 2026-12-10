package postgres

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestThemePreferences(t *testing.T) {
	t.Parallel()
	t.Run("account preferences remain independent when replaced", func(t *testing.T) {
		t.Parallel()
		store := testStore(t)
		ctx := t.Context()
		require.NoError(t, store.CreateLocalUser(ctx, "alice", "hash"))
		require.NoError(t, store.CreateLocalUser(ctx, "bob", "hash"))
		value, err := store.Theme(ctx, "alice")
		require.NoError(t, err)
		assert.Empty(t, value)
		require.NoError(t, store.SaveTheme(ctx, "alice", "dark"))
		require.NoError(t, store.SaveTheme(ctx, "bob", "light"))
		require.NoError(t, store.SaveTheme(ctx, "alice", "custom"))
		value, err = store.Theme(ctx, "alice")
		require.NoError(t, err)
		assert.Equal(t, "custom", value)
		value, err = store.Theme(ctx, "bob")
		require.NoError(t, err)
		assert.Equal(t, "light", value)
	})
}
