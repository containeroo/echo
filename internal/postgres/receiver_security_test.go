package postgres

import (
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReceiverPreferences(t *testing.T) {
	t.Parallel()

	t.Run("persists preferences and icon for scoped reads and updates", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Ops"))
		r := createReceiver(
			t,
			s,
			ctx,
			signal.Receiver{
				Name:         "Webhook",
				Kind:         "webhook",
				Icon:         "slack",
				SkipRestored: true,
			},
		)

		assert.Equal(t, "slack", r.Icon)
		assert.True(t, r.SkipRestored)

		saved, err := s.Receiver(ctx, r.ID)
		require.NoError(t, err)
		assert.True(t, saved.SkipRestored)

		saved.Icon = "telegram"
		saved.SkipRestored = false
		saved.SkipMissing = true
		_, writeErr1 := s.SaveReceiver(ctx, saved)
		require.NoError(t, writeErr1)

		saved, err = s.Receiver(ctx, r.ID)
		require.NoError(t, err)
		assert.Equal(t, "telegram", saved.Icon)
		assert.True(t, saved.SkipMissing)
		assert.False(t, saved.SkipRestored)
	})
}

func TestReceiverSigningKey(t *testing.T) {
	t.Parallel()

	t.Run("preserves independent encrypted keys and supports rotation", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Webhooks"))
		r := signal.Receiver{
			Name: "Ops",
			Kind: "webhook",
			Settings: signal.ReceiverSettings{
				URL:    "https://example.org",
				Method: "PATCH",
			},
		}
		key, err := security.Generate()
		require.NoError(t, err)

		r.Settings.SigningKey = key
		first := createReceiver(t, s, ctx, r)
		r.Settings.SigningKey, err = security.Generate()
		require.NoError(t, err)

		r.Name = "Other"
		second := createReceiver(t, s, ctx, r)
		a, err := s.Receiver(ctx, first.ID)
		require.NoError(t, err)

		b, err := s.Receiver(ctx, second.ID)
		require.NoError(t, err)
		assert.True(t, security.ValidSecret(a.Settings.SigningKey))
		assert.NotEqual(t, a.Settings.SigningKey, b.Settings.SigningKey)
		assert.Equal(t, "PATCH", a.Settings.Method)

		var sealed []byte
		scanErr := s.db.QueryRow(
			ctx,
			`
SELECT encrypted_settings
FROM receivers
WHERE id = $1
`,
			first.ID,
		).Scan(&sealed)
		require.NoError(t, scanErr)
		assert.NotContains(t, string(sealed), a.Settings.SigningKey)

		r.ID = first.ID
		r.Settings.SigningKey = ""
		r.KeepSigningKey = true
		_, writeErr2 := s.SaveReceiver(ctx, r)
		require.NoError(t, writeErr2)

		kept, err := s.Receiver(ctx, r.ID)
		require.NoError(t, err)
		assert.Equal(t, a.Settings.SigningKey, kept.Settings.SigningKey)

		r.KeepSigningKey = false
		r.Settings.SigningKey, err = security.Generate()
		require.NoError(t, err)
		_, writeErr3 := s.SaveReceiver(ctx, r)
		require.NoError(t, writeErr3)

		rotated, err := s.Receiver(ctx, r.ID)
		require.NoError(t, err)
		assert.Equal(t, r.Settings.SigningKey, rotated.Settings.SigningKey)

		r.Settings.SigningKey = ""
		_, writeErr4 := s.SaveReceiver(ctx, r)
		require.NoError(t, writeErr4)

		disabled, err := s.Receiver(ctx, r.ID)
		require.NoError(t, err)
		assert.Empty(t, disabled.Settings.SigningKey)
	})

	t.Run("new webhook is unsigned by default", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Unsigned"))
		r := createReceiver(
			t,
			s,
			ctx,
			signal.Receiver{
				Name: "Ops",
				Kind: "webhook",
				Settings: signal.ReceiverSettings{
					URL: "https://example.org",
				},
			},
		)
		saved, err := s.Receiver(ctx, r.ID)
		require.NoError(t, err)
		assert.Empty(t, saved.Settings.SigningKey)
	})
}

func TestReceiverForTest(t *testing.T) {
	t.Parallel()

	t.Run("resolves current scoped secrets without changing saved settings or history", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Ops"))
		createSecretErr := s.CreateSecret(
			ctx,
			secret.Input{
				Name:   "token",
				Source: secret.Encrypted,
				Value:  "old",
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
		require.NoError(t, s.RotateSecret(ctx, "token", "current"))

		resolved, err := s.ReceiverForTest(ctx, r.ID)
		require.NoError(t, err)
		assert.Equal(t, "Bearer current", resolved.Settings.Headers["Authorization"])

		saved, err := s.Receiver(ctx, r.ID)
		require.NoError(t, err)
		assert.Equal(t, "Bearer ${token}", saved.Settings.Headers["Authorization"])

		events, err := s.Events(ctx)
		require.NoError(t, err)
		assert.Empty(t, events)

		var count int
		scanErr := s.db.QueryRow(ctx, `
SELECT count(*)
FROM deliveries
`).Scan(&count)
		require.NoError(t, scanErr)
		assert.Zero(t, count)
	})

	t.Run("rejects viewers and cross-group or global receiver IDs", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		a := createGroup(t, s, "A")
		b := createGroup(t, s, "B")
		r := createReceiver(
			t,
			s,
			scoped(t, "admin", a),
			signal.Receiver{Name: "A", Kind: "webhook"},
		)
		global := createReceiver(
			t,
			s,
			globalScope(t, "admin"),
			signal.Receiver{
				Name: "Global",
				Kind: "webhook",
			},
		)
		require.NoError(t, s.CreateLocalUser(t.Context(), "alice", "hash"))

		setMembershipErr := s.SetMembership(
			t.Context(),
			"admin",
			a,
			"alice",
			group.Viewer,
		)
		require.NoError(t, setMembershipErr)

		_, err := s.ReceiverForTest(scoped(t, "alice", a), r.ID)
		require.ErrorIs(t, err, group.ErrForbidden)

		setMembershipErr2 := s.SetMembership(
			t.Context(),
			"admin",
			a,
			"alice",
			group.Member,
		)
		require.NoError(t, setMembershipErr2)

		_, err = s.ReceiverForTest(scoped(t, "alice", a), r.ID)
		require.NoError(t, err)

		_, err = s.ReceiverForTest(scoped(t, "alice", a), global.ID)
		require.ErrorIs(t, err, signal.ErrUnknown)

		_, err = s.ReceiverForTest(globalScope(t, "alice"), global.ID)
		require.ErrorIs(t, err, group.ErrForbidden)

		_, err = s.ReceiverForTest(scoped(t, "admin", b), r.ID)
		require.ErrorIs(t, err, signal.ErrUnknown)

		_, err = s.ReceiverForTest(globalScope(t, "admin"), global.ID)
		require.NoError(t, err)
	})

	t.Run("rejects an unavailable deployment secret", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Ops"))
		createSecretErr := s.CreateSecret(
			ctx,
			secret.Input{
				Name:   "token",
				Source: secret.File,
				Value:  "missing-test-file-0123456789",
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
		resolved, err := s.ReceiverForTest(ctx, r.ID)
		require.ErrorIs(t, err, secret.ErrUnavailable)
		assert.Empty(t, resolved.ID)
	})
}
