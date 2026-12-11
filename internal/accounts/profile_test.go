package accounts

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProfileLabel(t *testing.T) {
	t.Parallel()

	t.Run("user preference wins over provider metadata", func(t *testing.T) {
		t.Parallel()

		profile := Profile{
			Email:               "alice@example.test",
			DisplayName:         "Alice Provider",
			DisplayNameOverride: "Alice Preferred",
		}
		assert.Equal(t, "Alice Preferred", profile.Label("alice"))
	})

	t.Run("provider name wins over username", func(t *testing.T) {
		t.Parallel()

		profile := Profile{DisplayName: "Alice Provider"}
		assert.Equal(t, "Alice Provider", profile.Label("alice"))
	})

	t.Run("falls back to username then email", func(t *testing.T) {
		t.Parallel()

		profile := Profile{Email: "alice@example.test"}
		assert.Equal(t, "alice", profile.Label("alice"))
		assert.Equal(t, "alice@example.test", profile.Label(""))
		assert.Empty(t, (Profile{}).Label(""))
	})
}

func TestValidDisplayName(t *testing.T) {
	t.Parallel()

	t.Run("empty value resets the override", func(t *testing.T) {
		t.Parallel()

		assert.True(t, ValidDisplayName(""))
	})

	t.Run("limits Unicode code points rather than bytes", func(t *testing.T) {
		t.Parallel()

		assert.True(t, ValidDisplayName(strings.Repeat("é", MaxDisplayNameLength)))
		assert.False(t, ValidDisplayName(strings.Repeat("é", MaxDisplayNameLength+1)))
	})

	t.Run("rejects malformed UTF-8 and control characters", func(t *testing.T) {
		t.Parallel()

		assert.False(t, ValidDisplayName("Alice\xff"))
		assert.False(t, ValidDisplayName("Alice\nBob"))
		assert.False(t, ValidDisplayName("Alice\u0085Bob"))
	})
}

// profileAccountFixture captures display name changes and external profile synchronization.
type profileAccountFixture struct {
	// Repository supplies the operations outside this fixture.
	Repository
	// username records the account name passed to the repository.
	username string
	// value captures the value submitted to the repository.
	value string
	// link captures the external identity being linked or resolved.
	link IdentityLink
	// email captures the external profile's email address.
	email string
	// name captures the name passed to the repository.
	name string
}

// SaveDisplayNameOverride captures the account and requested display name.
func (f *profileAccountFixture) SaveDisplayNameOverride(_ context.Context, username, value string) error {
	f.username, f.value = username, value
	return nil
}

// SyncExternalProfile captures the identity and profile supplied by the provider.
func (f *profileAccountFixture) SyncExternalProfile(_ context.Context, link IdentityLink, email, name string) error {
	f.link, f.email, f.name = link, email, name
	return nil
}

func TestUpdateDisplayName(t *testing.T) {
	t.Parallel()

	t.Run("only updates authenticated account preference", func(t *testing.T) {
		t.Parallel()

		repo := &profileAccountFixture{}
		require.NoError(t, New(repo, true, "").UpdateDisplayName(t.Context(), User{Name: "alice"}, " Alice Preferred "))
		assert.Equal(t, "alice", repo.username)
		assert.Equal(t, "Alice Preferred", repo.value)
	})

	t.Run("rejects anonymous and invalid values before persistence", func(t *testing.T) {
		t.Parallel()

		s := New(nil, true, "")
		require.ErrorIs(t, s.UpdateDisplayName(t.Context(), User{}, "Alice"), ErrInvalidLocalInput)
		require.ErrorIs(t, s.UpdateDisplayName(t.Context(), User{Name: "alice"}, "Alice\nBob"), ErrInvalidLocalInput)
	})
}

func TestSyncExternalProfile(t *testing.T) {
	t.Parallel()

	t.Run("invalid provider name does not discard valid email", func(t *testing.T) {
		t.Parallel()

		repo := &profileAccountFixture{}
		actor := User{
			Name:    "alice",
			Issuer:  "issuer",
			Subject: "subject",
		}
		require.NoError(t, New(repo, true, "issuer").SyncExternalProfile(t.Context(), actor, " alice@example.test ", "Bad\x00Name"))
		assert.Equal(t, IdentityLink{
			Username: "alice",
			Issuer:   "issuer",
			Subject:  "subject",
		}, repo.link)
		assert.Equal(t, "alice@example.test", repo.email)
		assert.Empty(t, repo.name)
	})

	t.Run("all absent or invalid claims cause no write", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, New(nil, true, "issuer").SyncExternalProfile(t.Context(), User{Name: "alice"}, strings.Repeat("a", 321), ""))
	})
}
