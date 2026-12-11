package group

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAllows(t *testing.T) {
	t.Parallel()

	t.Run("viewer only reads", func(t *testing.T) {
		t.Parallel()

		assert.True(t, Viewer.Allows(Viewer))
		assert.False(t, Viewer.Allows(Member))
		assert.False(t, Viewer.Allows(Manager))
	})

	t.Run("member reads and writes", func(t *testing.T) {
		t.Parallel()

		assert.True(t, Member.Allows(Viewer))
		assert.True(t, Member.Allows(Member))
		assert.False(t, Member.Allows(Manager))
	})

	t.Run("manager includes lower roles", func(t *testing.T) {
		t.Parallel()

		assert.True(t, Manager.Allows(Viewer))
		assert.True(t, Manager.Allows(Member))
		assert.True(t, Manager.Allows(Manager))
	})

	t.Run("unknown role fails closed", func(t *testing.T) {
		t.Parallel()

		assert.False(t, Role("").Allows(Viewer))
		assert.False(t, Manager.Allows(Role("admin")))
	})
}

func TestScope(t *testing.T) {
	t.Parallel()

	t.Run("context scope is explicit and defaults to no actor", func(t *testing.T) {
		t.Parallel()

		require.Empty(t, FromContext(t.Context()))

		scope := Scope{Actor: "alice", GroupID: "group"}
		assert.Equal(t, scope, FromContext(WithScope(t.Context(), scope)))
		assert.Empty(t, FromContext(t.Context()))
	})
}

func TestValidName(t *testing.T) {
	t.Parallel()

	t.Run("accepts names at the byte limit", func(t *testing.T) {
		t.Parallel()

		assert.True(t, ValidName("Infrastructure"))
		assert.True(t, ValidName(strings.Repeat("a", maxNameLength)))
		assert.False(t, ValidName(strings.Repeat("a", maxNameLength+1)))
	})

	t.Run("rejects blank names", func(t *testing.T) {
		t.Parallel()

		assert.False(t, ValidName(""))
		assert.False(t, ValidName(" \t\n"))
	})
}
