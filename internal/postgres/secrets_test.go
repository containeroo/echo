package postgres

import (
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSecrets(t *testing.T) {
	t.Parallel()

	t.Run("stores encrypted values and exposes metadata only", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Infra"))
		createSecretErr := s.CreateSecret(
			ctx,
			secret.Input{
				Name:   "token",
				Source: secret.Encrypted,
				Value:  "private-token",
			},
		)
		require.NoError(t, createSecretErr)

		list, err := s.Secrets(ctx)
		require.NoError(t, err)
		assert.Equal(t, []secret.Entry{{Name: "token", Source: secret.Encrypted}}, list)
		metadata, err := s.SecretMetadata(ctx, "token")
		require.NoError(t, err)
		assert.Equal(t, list[0], metadata)
		other := scoped(t, "admin", createGroup(t, s, "Other"))
		_, err = s.SecretMetadata(other, "token")
		assert.ErrorIs(t, err, secret.ErrUnavailable)

		var sealed []byte
		scanErr := s.db.QueryRow(ctx, `
SELECT encrypted_value
FROM secrets
WHERE name = 'token'
`).Scan(&sealed)
		require.NoError(t, scanErr)
		assert.NotContains(t, string(sealed), "private-token")

		createSecretErr2 := s.CreateSecret(
			ctx,
			secret.Input{
				Name:   "token",
				Source: secret.Encrypted,
				Value:  "another-token",
			},
		)
		require.ErrorIs(t, createSecretErr2, secret.ErrExists)
	})

	t.Run("group members cannot manage external bindings or global secrets", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		id := createGroup(t, s, "Infra")
		require.NoError(t, s.CreateLocalUser(t.Context(), "alice", "hash"))

		setMembershipErr := s.SetMembership(
			t.Context(),
			"admin",
			id,
			"alice",
			group.Member,
		)
		require.NoError(t, setMembershipErr)

		ctx := scoped(t, "alice", id)
		createSecretErr := s.CreateSecret(
			ctx,
			secret.Input{
				Name:   "own",
				Source: secret.Encrypted,
				Value:  "allowed",
			},
		)
		require.NoError(t, createSecretErr)

		createSecretErr2 := s.CreateSecret(
			ctx,
			secret.Input{
				Name:   "env",
				Source: secret.Environment,
				Value:  "ECHO__SECRET__TEST",
			},
		)
		require.ErrorIs(t, createSecretErr2, group.ErrForbidden)

		admin := scoped(t, "admin", id)
		createSecretErr3 := s.CreateSecret(
			admin,
			secret.Input{
				Name:   "env",
				Source: secret.Environment,
				Value:  "ECHO__SECRET__TEST",
			},
		)
		require.NoError(t, createSecretErr3)

		rotateSecretErr := s.RotateSecret(ctx, "env", "ECHO__SECRET__OTHER")
		require.ErrorIs(t, rotateSecretErr, group.ErrForbidden)
		require.ErrorIs(t, s.DeleteSecret(ctx, "env"), group.ErrForbidden)

		_, err := s.Secrets(globalScope(t, "alice"))
		require.ErrorIs(t, err, group.ErrForbidden)

		setMembershipErr2 := s.SetMembership(
			t.Context(),
			"admin",
			id,
			"alice",
			group.Viewer,
		)
		require.NoError(t, setMembershipErr2)

		_, err = s.Secrets(ctx)
		require.ErrorIs(t, err, group.ErrForbidden)
	})

	t.Run("rejects cross-scope dependencies and missing references", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		a := scoped(t, "admin", createGroup(t, s, "A"))
		b := scoped(t, "admin", createGroup(t, s, "B"))
		createSecretErr := s.CreateSecret(
			a,
			secret.Input{
				Name:   "local",
				Source: secret.Encrypted,
				Value:  "local-value",
			},
		)
		require.NoError(t, createSecretErr)

		createSecretErr2 := s.CreateSecret(
			globalScope(t, "admin"),
			secret.Input{
				Name:   "global",
				Source: secret.Encrypted,
				Value:  "global-value",
			},
		)
		require.NoError(t, createSecretErr2)

		_, saveReceiverErr := s.SaveReceiver(
			b,
			signal.Receiver{
				Name: "invalid",
				Kind: "webhook",
				Settings: signal.ReceiverSettings{
					URL: "https://example.org",
					Headers: map[string]string{
						"Authorization": "Bearer ${local}",
					},
				},
			},
		)
		require.ErrorIs(t, saveReceiverErr, signal.ErrInvalid)

		_, saveReceiverErr2 := s.SaveReceiver(
			a,
			signal.Receiver{
				Name: "invalid",
				Kind: "webhook",
				Settings: signal.ReceiverSettings{
					URL: "https://example.org",
					Headers: map[string]string{
						"Authorization": "Bearer ${global}",
					},
				},
			},
		)
		require.ErrorIs(t, saveReceiverErr2, signal.ErrInvalid)

		records, err := s.Receivers(b)
		require.NoError(t, err)
		assert.Empty(t, records)
	})

	t.Run("prevents deletion until receiver references are removed", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Infra"))
		createSecretErr := s.CreateSecret(
			ctx,
			secret.Input{
				Name:   "token",
				Source: secret.Encrypted,
				Value:  "credential",
			},
		)
		require.NoError(t, createSecretErr)

		r := createReceiver(
			t,
			s,
			ctx,
			signal.Receiver{
				Name: "Ops",
				Kind: "webhook",
				Settings: signal.ReceiverSettings{
					URL: "https://example.org",
					Headers: map[string]string{
						"Authorization": "Bearer ${token}",
					},
				},
			},
		)
		list, err := s.Secrets(ctx)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.EqualValues(t, 1, list[0].UsedBy)
		assert.Equal(t, []secret.ReceiverReference{{
			ID:   r.ID,
			Name: "Ops",
			Slug: "ops",
		}}, list[0].Receivers)
		metadata, err := s.SecretMetadata(ctx, "token")
		require.NoError(t, err)
		assert.Equal(t, list[0], metadata)
		require.ErrorIs(t, s.DeleteSecret(ctx, "token"), secret.ErrInUse)

		saved, err := s.Receiver(ctx, r.ID)
		require.NoError(t, err)
		assert.Equal(t, "Bearer ${token}", saved.Settings.Headers["Authorization"])
		require.NoError(t, s.DeleteReceiver(ctx, r.ID))
		metadata, err = s.SecretMetadata(ctx, "token")
		require.NoError(t, err)
		assert.Zero(t, metadata.UsedBy)
		assert.Empty(t, metadata.Receivers)
		require.NoError(t, s.DeleteSecret(ctx, "token"))
	})

	t.Run("group deletion cascades both receivers and secrets", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		id := createGroup(t, s, "Infra")
		ctx := scoped(t, "admin", id)
		createSecretErr := s.CreateSecret(
			ctx,
			secret.Input{
				Name:   "token",
				Source: secret.Encrypted,
				Value:  "credential",
			},
		)
		require.NoError(t, createSecretErr)

		createReceiver(
			t,
			s,
			ctx,
			signal.Receiver{
				Name: "Ops",
				Kind: "webhook",
				Settings: signal.ReceiverSettings{
					URL: "${token}",
				},
			},
		)
		require.NoError(t, s.DeleteGroup(t.Context(), "admin", id))

		var count int
		scanErr := s.db.QueryRow(
			t.Context(),
			`
SELECT count(*)
FROM secrets
WHERE group_id = $1
`,
			id,
		).Scan(&count)
		require.NoError(t, scanErr)
		assert.Zero(t, count)
	})
}

func TestSecretValue(t *testing.T) {
	t.Parallel()

	t.Run("group member reveals and edits a stored credential", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		id := createGroup(t, s, "Infra")
		require.NoError(t, s.CreateLocalUser(t.Context(), "alice", "hash"))

		setMembershipErr := s.SetMembership(
			t.Context(),
			"admin",
			id,
			"alice",
			group.Member,
		)
		require.NoError(t, setMembershipErr)

		ctx := scoped(t, "alice", id)
		createSecretErr := s.CreateSecret(
			ctx,
			secret.Input{
				Name:   "token",
				Source: secret.Encrypted,
				Value:  "old-value",
			},
		)
		require.NoError(t, createSecretErr)

		value, err := s.SecretValue(ctx, "token")
		require.NoError(t, err)
		assert.Equal(t, "old-value", value)
		require.NoError(t, s.RotateSecret(ctx, "token", "new-value"))

		value, err = s.SecretValue(ctx, "token")
		require.NoError(t, err)
		assert.Equal(t, "new-value", value)

		setMembershipErr2 := s.SetMembership(
			t.Context(),
			"admin",
			id,
			"alice",
			group.Viewer,
		)
		require.NoError(t, setMembershipErr2)

		value, err = s.SecretValue(ctx, "token")
		require.ErrorIs(t, err, group.ErrForbidden)
		assert.Empty(t, value)
	})

	t.Run("external bindings are readable only by administrators", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		id := createGroup(t, s, "Infra")
		admin := scoped(t, "admin", id)
		createSecretErr := s.CreateSecret(
			admin,
			secret.Input{
				Name:   "token",
				Source: secret.Environment,
				Value:  "ECHO__SECRET__TOKEN",
			},
		)
		require.NoError(t, createSecretErr)
		require.NoError(t, s.CreateLocalUser(t.Context(), "alice", "hash"))

		setMembershipErr := s.SetMembership(
			t.Context(),
			"admin",
			id,
			"alice",
			group.Manager,
		)
		require.NoError(t, setMembershipErr)

		value, err := s.SecretValue(scoped(t, "alice", id), "token")
		require.ErrorIs(t, err, group.ErrForbidden)
		assert.Empty(t, value)

		value, err = s.SecretValue(admin, "token")
		require.NoError(t, err)
		assert.Equal(t, "ECHO__SECRET__TOKEN", value)
	})

	t.Run("unrelated group and global secrets cannot be revealed", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		a := createGroup(t, s, "A")
		b := createGroup(t, s, "B")
		createSecretErr := s.CreateSecret(
			scoped(t, "admin", b),
			secret.Input{
				Name:   "token",
				Source: secret.Encrypted,
				Value:  "private-b",
			},
		)
		require.NoError(t, createSecretErr)

		createSecretErr2 := s.CreateSecret(
			globalScope(t, "admin"),
			secret.Input{
				Name:   "token",
				Source: secret.Encrypted,
				Value:  "private-global",
			},
		)
		require.NoError(t, createSecretErr2)
		require.NoError(t, s.CreateLocalUser(t.Context(), "alice", "hash"))

		setMembershipErr := s.SetMembership(
			t.Context(),
			"admin",
			a,
			"alice",
			group.Member,
		)
		require.NoError(t, setMembershipErr)

		value, err := s.SecretValue(scoped(t, "alice", a), "token")
		require.ErrorIs(t, err, secret.ErrUnavailable)
		assert.Empty(t, value)

		value, err = s.SecretValue(scoped(t, "alice", b), "token")
		require.ErrorIs(t, err, group.ErrForbidden)
		assert.Empty(t, value)

		value, err = s.SecretValue(globalScope(t, "alice"), "token")
		require.ErrorIs(t, err, group.ErrForbidden)
		assert.Empty(t, value)
	})
}
