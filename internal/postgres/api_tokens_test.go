package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPITokens(t *testing.T) {
	t.Parallel()

	t.Run("group ownership survives creator membership removal", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		id := createGroup(t, s, "HQ")
		other := createGroup(t, s, "Other")
		require.NoError(t, s.CreateLocalUser(ctx, "alice", "hash"))

		setMembershipErr := s.SetMembership(
			ctx,
			"admin",
			id,
			"alice",
			group.Manager,
		)
		require.NoError(t, setMembershipErr)

		entry, value, err := s.CreateToken(
			ctx,
			"alice",
			apitoken.Input{
				Kind:    apitoken.Group,
				Name:    "CI",
				GroupID: id,
			},
		)
		require.NoError(t, err)
		require.NotEmpty(t, entry.ID)

		setMembershipErr2 := s.SetMembership(
			ctx,
			"admin",
			id,
			"alice",
			"",
		)
		require.NoError(t, setMembershipErr2)

		p, err := s.AuthenticateToken(ctx, security.Digest(value))
		require.NoError(t, err)
		assert.Empty(t, p.Username)
		assert.Equal(t, entry.ID, p.TokenID)

		machine := apitoken.WithPrincipal(ctx, p)
		role, err := s.GroupRole(machine, "", id)
		require.NoError(t, err)
		assert.Equal(t, group.Member, role)

		role, err = s.GroupRole(machine, "", other)
		require.NoError(t, err)
		assert.Empty(t, role)

		visible, err := s.Group(machine, "", id)
		require.NoError(t, err)
		assert.Equal(t, group.Member, visible.Role)
		_, err = s.Group(machine, "", other)
		assert.ErrorIs(t, err, group.ErrNotFound)

		scope := group.WithScope(machine, group.Scope{GroupID: id})
		created, err := s.SaveSignal(scope, signal.SaveRequest{Title: "CI", ExpectedEvery: time.Hour})
		require.NoError(t, err)

		records, err := s.Signals(scope)
		require.NoError(t, err)
		require.Len(t, records, 1)
		assert.Equal(t, created, records[0].ID)

		deleteSignalErr := s.DeleteSignal(group.WithScope(machine, group.Scope{GroupID: other}), created)
		assert.ErrorIs(t, deleteSignalErr, group.ErrForbidden)

		revokeTokenErr := s.RevokeToken(
			ctx,
			"admin",
			apitoken.Group,
			id,
			entry.ID,
		)
		require.NoError(t, revokeTokenErr)

		_, err = s.AuthenticateToken(ctx, security.Digest(value))
		assert.ErrorIs(t, err, apitoken.ErrCredentials)
		assert.ErrorIs(t, s.DeleteSignal(scope, created), group.ErrForbidden)
	})

	t.Run("personal permission follows live membership and selected scope", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		id := createGroup(t, s, "HQ")
		other := createGroup(t, s, "Other")
		require.NoError(t, s.CreateLocalUser(ctx, "alice", "hash"))

		setMembershipErr := s.SetMembership(
			ctx,
			"admin",
			id,
			"alice",
			group.Member,
		)
		require.NoError(t, setMembershipErr)

		setMembershipErr2 := s.SetMembership(
			ctx,
			"admin",
			other,
			"alice",
			group.Member,
		)
		require.NoError(t, setMembershipErr2)

		_, value, err := s.CreateToken(
			ctx,
			"alice",
			apitoken.Input{
				Kind:     apitoken.Personal,
				Name:     "Script",
				GroupIDs: []string{id},
			},
		)
		require.NoError(t, err)

		p, err := s.AuthenticateToken(ctx, security.Digest(value))
		require.NoError(t, err)

		machine := apitoken.WithPrincipal(ctx, p)
		groups, err := s.Groups(machine, "alice")
		require.NoError(t, err)
		require.Len(t, groups, 1)
		assert.Equal(t, id, groups[0].ID)

		setMembershipErr3 := s.SetMembership(
			ctx,
			"admin",
			id,
			"alice",
			group.Viewer,
		)
		require.NoError(t, setMembershipErr3)

		role, err := s.GroupRole(machine, "alice", id)
		require.NoError(t, err)
		assert.Equal(t, group.Viewer, role)

		scope := group.WithScope(machine, group.Scope{GroupID: id, Actor: "alice"})
		_, saveSignalErr := s.SaveSignal(scope, signal.SaveRequest{Title: "Denied", ExpectedEvery: time.Hour})
		assert.ErrorIs(t, saveSignalErr, group.ErrForbidden)
		require.NoError(t, s.SetLocalAccess(ctx, "admin", "alice", false))

		_, err = s.AuthenticateToken(ctx, security.Digest(value))
		assert.ErrorIs(t, err, apitoken.ErrCredentials)
	})

	t.Run("read only instance cannot mutate even through repository", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		id := createGroup(t, s, "HQ")
		_, value, err := s.CreateToken(
			ctx,
			"admin",
			apitoken.Input{
				Kind:     apitoken.Instance,
				Name:     "Monitor",
				ReadOnly: true,
			},
		)
		require.NoError(t, err)

		p, err := s.AuthenticateToken(ctx, security.Digest(value))
		require.NoError(t, err)

		machine := apitoken.WithPrincipal(ctx, p)
		role, err := s.GroupRole(machine, "", id)
		require.NoError(t, err)
		assert.Equal(t, group.Viewer, role)
		_, writeErr1 := s.CreateGroup(machine, "", "Denied")
		assert.ErrorIs(t, writeErr1, group.ErrForbidden)

		scope := group.WithScope(machine, group.Scope{Global: true})
		createSecretErr := s.CreateSecret(
			scope,
			secret.Input{
				Name:   "denied",
				Source: secret.Encrypted,
				Value:  "value",
			},
		)
		assert.ErrorIs(t, createSecretErr, group.ErrForbidden)
	})

	t.Run("token management restricted to browser managers", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		id := createGroup(t, s, "HQ")
		require.NoError(t, s.CreateLocalUser(ctx, "alice", "hash"))

		setMembershipErr := s.SetMembership(
			ctx,
			"admin",
			id,
			"alice",
			group.Member,
		)
		require.NoError(t, setMembershipErr)

		_, _, err := s.CreateToken(
			ctx,
			"alice",
			apitoken.Input{
				Kind:    apitoken.Group,
				Name:    "Denied",
				GroupID: id,
			},
		)
		assert.ErrorIs(t, err, group.ErrForbidden)

		_, value, err := s.CreateToken(ctx, "admin", apitoken.Input{Kind: apitoken.Instance, Name: "CI"})
		require.NoError(t, err)

		p, err := s.AuthenticateToken(ctx, security.Digest(value))
		require.NoError(t, err)

		_, _, err = s.CreateToken(
			apitoken.WithPrincipal(ctx, p),
			"admin",
			apitoken.Input{
				Kind: apitoken.Instance,
				Name: "Denied",
			},
		)
		assert.ErrorIs(t, err, group.ErrForbidden)
	})

	t.Run("administrator oversight lists and revokes tokens of every ownership kind", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		id := createGroup(t, s, "HQ")
		require.NoError(t, s.CreateLocalUser(ctx, "alice", "hash"))
		personal, _, err := s.CreateToken(ctx, "admin", apitoken.Input{
			Kind:      apitoken.Personal,
			Name:      "Personal",
			AllGroups: true,
		})
		require.NoError(t, err)
		machine, _, err := s.CreateToken(ctx, "admin", apitoken.Input{
			Kind:    apitoken.Group,
			Name:    "Group",
			GroupID: id,
		})
		require.NoError(t, err)
		instance, _, err := s.CreateToken(ctx, "admin", apitoken.Input{Kind: apitoken.Instance, Name: "Instance"})
		require.NoError(t, err)

		entries, err := s.Tokens(ctx, "admin", apitoken.AllKinds, "")
		require.NoError(t, err)
		require.Len(t, entries, 3)
		_, err = s.Tokens(ctx, "alice", apitoken.AllKinds, "")
		assert.ErrorIs(t, err, group.ErrForbidden)
		assert.ErrorIs(t, s.RevokeToken(ctx, "alice", apitoken.AllKinds, "", personal.ID), group.ErrForbidden)

		entries, err = s.Tokens(ctx, "admin", apitoken.Instance, "")
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, instance.ID, entries[0].ID)
		assert.ErrorIs(t, s.RevokeToken(ctx, "admin", apitoken.Instance, "", machine.ID), apitoken.ErrNotFound)

		require.NoError(t, s.RevokeToken(ctx, "admin", apitoken.AllKinds, "", personal.ID))
		require.NoError(t, s.RevokeToken(ctx, "admin", apitoken.AllKinds, "", machine.ID))
		require.NoError(t, s.RevokeToken(ctx, "admin", apitoken.AllKinds, "", instance.ID))
		entries, err = s.Tokens(ctx, "admin", apitoken.AllKinds, "")
		require.NoError(t, err)
		assert.Empty(t, entries)
	})

	t.Run("credential not exposed by metadata or direct reveal", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		id := createGroup(t, s, "HQ")
		createSecretErr := s.CreateSecret(
			scoped(t, "admin", id),
			secret.Input{
				Name:   "token",
				Source: secret.Encrypted,
				Value:  "example-private",
			},
		)
		require.NoError(t, createSecretErr)

		entry, value, err := s.CreateToken(
			ctx,
			"admin",
			apitoken.Input{
				Kind:    apitoken.Group,
				Name:    "CI",
				GroupID: id,
			},
		)
		require.NoError(t, err)

		entries, err := s.Tokens(ctx, "admin", apitoken.AllKinds, "")
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, entry.ID, entries[0].ID)
		assert.Equal(t, "HQ", entries[0].GroupName)

		var stored []byte
		scanErr := s.db.QueryRow(
			ctx,
			`
SELECT token_hash
FROM api_tokens
WHERE id = $1
`,
			entry.ID,
		).Scan(&stored)
		require.NoError(t, scanErr)
		assert.Equal(t, security.Digest(value), stored)

		p, err := s.AuthenticateToken(ctx, stored)
		require.NoError(t, err)

		scope := group.WithScope(apitoken.WithPrincipal(ctx, p), group.Scope{GroupID: id})
		_, err = s.SecretValue(scope, "token")
		assert.ErrorIs(t, err, group.ErrForbidden)

		secrets, err := s.Secrets(scope)
		require.NoError(t, err)
		require.Len(t, secrets, 1)
		assert.Equal(t, "token", secrets[0].Name)
	})

	t.Run("expiration and group deletion invalidate tokens", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		id := createGroup(t, s, "HQ")
		entry, value, err := s.CreateToken(
			ctx,
			"admin",
			apitoken.Input{
				Kind:    apitoken.Group,
				Name:    "Expiring",
				GroupID: id,
			},
		)
		require.NoError(t, err)

		_, err = s.db.Exec(
			ctx,
			`
UPDATE api_tokens
SET expires_at = now() - interval '1 second'
WHERE id = $1
`,
			entry.ID,
		)
		require.NoError(t, err)

		_, err = s.AuthenticateToken(ctx, security.Digest(value))
		assert.ErrorIs(t, err, apitoken.ErrCredentials)

		_, value, err = s.CreateToken(
			ctx,
			"admin",
			apitoken.Input{
				Kind:    apitoken.Group,
				Name:    "Deleted group",
				GroupID: id,
			},
		)
		require.NoError(t, err)
		require.NoError(t, s.DeleteGroup(ctx, "admin", id))

		_, err = s.AuthenticateToken(ctx, security.Digest(value))
		assert.ErrorIs(t, err, apitoken.ErrCredentials)
	})
}
