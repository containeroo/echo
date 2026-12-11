package accounts

import (
	"context"
	"strings"
	"testing"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/appkit/auth/local"
	"github.com/containeroo/echo/internal/group"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// localAccountFixture simulates credential lookups and records password changes.
type localAccountFixture struct {
	// accountRepoFixture provides the common account repository behavior.
	accountRepoFixture
	// hash holds the password hash used by the credential stub.
	hash string
	// lookupErr simulates a credential lookup failure.
	lookupErr error
	// changeErr simulates a password update failure.
	changeErr error
	// username records the account name passed to the repository.
	username string
	// oldHash captures the hash supplied for the current password.
	oldHash string
	// newHash captures the replacement password hash.
	newHash string
}

// LookupCredential returns the stored hash or the configured lookup error.
func (f *localAccountFixture) LookupCredential(_ context.Context, name string) (string, error) {
	f.username = name
	return f.hash, f.lookupErr
}

// ChangePassword captures both hashes for the password change assertion.
func (f *localAccountFixture) ChangePassword(_ context.Context, name, oldHash, newHash string) error {
	f.username, f.oldHash, f.newHash = name, oldHash, newHash
	return f.changeErr
}

// CreateLocalUser captures the account name and initial password hash.
func (f *localAccountFixture) CreateLocalUser(_ context.Context, name, hash string) error {
	f.username, f.newHash = name, hash
	return f.changeErr
}

func TestChangeLocalPassword(t *testing.T) {
	t.Parallel()

	t.Run("external session cannot change password", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, New(nil, true, "").ChangeLocalPassword(t.Context(), User{Name: "alice"}, "old-password", "new-password-123"), appkitauth.ErrForbidden)
	})

	t.Run("disabled recovery cannot change password", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, New(nil, false, "").ChangeLocalPassword(t.Context(), User{Name: "alice", Local: true}, "old-password", "new-password-123"), appkitauth.ErrForbidden)
	})

	t.Run("invalid replacement rejected before lookup", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, New(nil, true, "").ChangeLocalPassword(t.Context(), User{Name: "alice", Local: true}, "old-password", "short"), ErrInvalidLocalInput)
	})

	t.Run("missing credential does not reveal account state", func(t *testing.T) {
		t.Parallel()

		repo := &localAccountFixture{lookupErr: ErrNotFound}
		require.ErrorIs(t, New(repo, true, "").ChangeLocalPassword(t.Context(), User{Name: "alice", Local: true}, "old-password", "new-password-123"), appkitauth.ErrInvalidCredentials)
		assert.Empty(t, repo.newHash)
	})

	t.Run("wrong current password never writes", func(t *testing.T) {
		t.Parallel()

		hash, err := local.HashPassword("old-password-123")
		require.NoError(t, err)
		repo := &localAccountFixture{hash: hash}
		require.ErrorIs(t, New(repo, true, "").ChangeLocalPassword(t.Context(), User{Name: "alice", Local: true}, "wrong", "new-password-123"), appkitauth.ErrInvalidCredentials)
		assert.Empty(t, repo.newHash)
	})

	t.Run("passes original hash for atomic replacement", func(t *testing.T) {
		t.Parallel()

		hash, err := local.HashPassword("old-password-123")
		require.NoError(t, err)
		repo := &localAccountFixture{hash: hash}
		require.NoError(t, New(repo, true, "").ChangeLocalPassword(t.Context(), User{Name: "alice", Local: true}, "old-password-123", "new-password-123"))
		assert.Equal(t, "alice", repo.username)
		assert.Equal(t, hash, repo.oldHash)
		require.NoError(t, local.VerifyPassword(repo.newHash, "new-password-123"))
		assert.NotEqual(t, "new-password-123", repo.newHash)
	})

	t.Run("concurrent credential removal is rejected", func(t *testing.T) {
		t.Parallel()

		hash, err := local.HashPassword("old-password-123")
		require.NoError(t, err)
		repo := &localAccountFixture{hash: hash, changeErr: ErrNotFound}
		require.ErrorIs(t, New(repo, true, "").ChangeLocalPassword(t.Context(), User{Name: "alice", Local: true}, "old-password-123", "new-password-123"), appkitauth.ErrInvalidCredentials)
	})
}

func TestCreateLocalUser(t *testing.T) {
	t.Parallel()

	t.Run("non administrator cannot create account", func(t *testing.T) {
		t.Parallel()

		repo := &localAccountFixture{}
		require.ErrorIs(t, New(repo, true, "").CreateLocalUser(t.Context(), User{Name: "alice"}, "bob", "new-password-123"), appkitauth.ErrForbidden)
		assert.Empty(t, repo.newHash)
	})

	t.Run("disabled local login prevents creation", func(t *testing.T) {
		t.Parallel()

		repo := &localAccountFixture{admin: true}
		require.ErrorIs(t, New(repo, false, "").CreateLocalUser(t.Context(), User{Name: "alice"}, "bob", "new-password-123"), appkitauth.ErrForbidden)
		assert.Empty(t, repo.newHash)
	})

	t.Run("normalizes username and persists only hash", func(t *testing.T) {
		t.Parallel()

		repo := &localAccountFixture{admin: true}
		require.NoError(t, New(repo, true, "").CreateLocalUser(t.Context(), User{Name: "alice"}, " bob ", "new-password-123"))
		assert.Equal(t, "bob", repo.username)
		assert.NotEqual(t, "new-password-123", repo.newHash)
		require.NoError(t, local.VerifyPassword(repo.newHash, "new-password-123"))
	})
}

func TestSetLocalAccess(t *testing.T) {
	t.Parallel()

	t.Run("denied actor cannot disable another account", func(t *testing.T) {
		t.Parallel()

		repo := &accountRepoFixture{}
		require.ErrorIs(t, New(repo, true, "").SetLocalAccess(t.Context(), User{Name: "alice"}, "bob", false), appkitauth.ErrForbidden)
		assert.Zero(t, repo.mutations)
	})

	t.Run("maps transactional authorization rejection", func(t *testing.T) {
		t.Parallel()

		repo := &accountMutationFixture{admin: true, mutationErr: group.ErrForbidden}
		require.ErrorIs(t, New(repo, true, "").SetLocalAccess(t.Context(), User{Name: "alice"}, "bob", false), appkitauth.ErrForbidden)
	})
}

// accountMutationFixture injects local access update failures.
type accountMutationFixture struct {
	// accountRepoFixture provides the common account repository behavior.
	accountRepoFixture
	// mutationErr simulates a failed access change.
	mutationErr error
}

// SetLocalAccess simulates the requested local-login access change.
func (f *accountMutationFixture) SetLocalAccess(context.Context, string, string, bool) error {
	return f.mutationErr
}
