package accounts

import (
	"context"
	"errors"
	"testing"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// accountRepoFixture embeds the unused methods so unexpected persistence calls fail the test.
type accountRepoFixture struct {
	Repository
	admin     bool
	err       error
	actor     string
	target    string
	enabled   bool
	mutations int
}

func (f *accountRepoFixture) IsAdministrator(_ context.Context, actor string) (bool, error) {
	f.actor = actor
	return f.admin, f.err
}

func (f *accountRepoFixture) SetAdministrator(_ context.Context, actor, target string, enabled bool) error {
	f.actor, f.target, f.enabled = actor, target, enabled
	f.mutations++
	return f.err
}

func (f *accountRepoFixture) SetLocalAccess(_ context.Context, actor, target string, enabled bool) error {
	f.actor, f.target, f.enabled = actor, target, enabled
	f.mutations++
	return f.err
}

func TestRequireAdministrator(t *testing.T) {
	t.Parallel()

	t.Run("uses persisted role", func(t *testing.T) {
		t.Parallel()

		repo := &accountRepoFixture{admin: true}
		require.NoError(t, New(repo, true, "").RequireAdministrator(t.Context(), User{Name: "alice"}))
		assert.Equal(t, "alice", repo.actor)
	})

	t.Run("rejects non administrators", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, New(&accountRepoFixture{}, true, "").RequireAdministrator(t.Context(), User{Name: "alice"}), appkitauth.ErrForbidden)
	})

	t.Run("propagates repository failure", func(t *testing.T) {
		t.Parallel()

		failure := errors.New("repository unavailable")
		require.ErrorIs(t, New(&accountRepoFixture{err: failure}, true, "").RequireAdministrator(t.Context(), User{Name: "alice"}), failure)
	})
}

func TestSetAdministrator(t *testing.T) {
	t.Parallel()

	t.Run("denied actor cannot change role", func(t *testing.T) {
		t.Parallel()

		repo := &accountRepoFixture{}
		require.ErrorIs(t, New(repo, true, "").SetAdministrator(t.Context(), User{Name: "alice"}, "bob", true), appkitauth.ErrForbidden)
		assert.Zero(t, repo.mutations)
	})

	t.Run("passes actor and target to repository", func(t *testing.T) {
		t.Parallel()

		repo := &accountRepoFixture{admin: true}
		require.NoError(t, New(repo, true, "").SetAdministrator(t.Context(), User{Name: "alice"}, "bob", false))
		assert.Equal(t, "alice", repo.actor)
		assert.Equal(t, "bob", repo.target)
		assert.False(t, repo.enabled)
		assert.Equal(t, 1, repo.mutations)
	})
}
