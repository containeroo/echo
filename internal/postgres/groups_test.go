package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGroupPermissions(t *testing.T) {
	t.Parallel()

	t.Run("new accounts have no privileges until explicitly assigned", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		id := createGroup(t, s, "Infrastructure")
		require.NoError(t, s.CreateLocalUser(t.Context(), "alice", "hash"))

		admin, err := s.IsAdministrator(t.Context(), "alice")
		require.NoError(t, err)
		assert.False(t, admin)

		groups, err := s.Groups(t.Context(), "alice")
		require.NoError(t, err)
		assert.Empty(t, groups)
		_, err = s.Group(t.Context(), "alice", id)
		assert.ErrorIs(t, err, group.ErrNotFound)

		_, createGroupErr := s.CreateGroup(t.Context(), "alice", "Forbidden")
		assert.ErrorIs(t, createGroupErr, group.ErrForbidden)

		setMembershipErr := s.SetMembership(
			t.Context(),
			"alice",
			id,
			"alice",
			group.Manager,
		)
		assert.ErrorIs(t, setMembershipErr, group.ErrForbidden)

		setMembershipErr2 := s.SetMembership(
			t.Context(),
			"admin",
			id,
			"alice",
			group.Viewer,
		)
		require.NoError(t, setMembershipErr2)

		groups, err = s.Groups(t.Context(), "alice")
		require.NoError(t, err)
		require.Len(t, groups, 1)
		assert.Equal(t, group.Viewer, groups[0].Role)
		visible, err := s.Group(t.Context(), "alice", id)
		require.NoError(t, err)
		assert.Equal(t, groups[0], visible)
	})

	t.Run("viewer cannot modify and revocation takes effect on the next operation", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		id := createGroup(t, s, "Infrastructure")
		require.NoError(t, s.CreateLocalUser(t.Context(), "alice", "hash"))

		setMembershipErr := s.SetMembership(
			t.Context(),
			"admin",
			id,
			"alice",
			group.Viewer,
		)
		require.NoError(t, setMembershipErr)

		ctx := scoped(t, "alice", id)
		record := signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour}
		_, writeErr1 := s.SaveSignal(ctx, record)
		assert.ErrorIs(t, writeErr1, group.ErrForbidden)

		_, saveReceiverErr := s.SaveReceiver(ctx, signal.Receiver{Name: "Ops", Kind: "webhook"})
		assert.ErrorIs(t, saveReceiverErr, group.ErrForbidden)

		setMembershipErr2 := s.SetMembership(
			t.Context(),
			"admin",
			id,
			"alice",
			group.Member,
		)
		require.NoError(t, setMembershipErr2)

		m := createSignal(t, s, ctx, record)
		setMembershipErr3 := s.SetMembership(
			t.Context(),
			"admin",
			id,
			"alice",
			"",
		)
		require.NoError(t, setMembershipErr3)

		_, err := s.Signals(ctx)
		assert.ErrorIs(t, err, group.ErrForbidden)
		assert.ErrorIs(t, s.DeleteSignal(ctx, m.ID), group.ErrForbidden)

		records, err := s.Signals(scoped(t, "alice", ""))
		require.NoError(t, err)
		assert.Empty(t, records)
	})

	t.Run("manager delegates group roles but cannot grant instance administration", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		id := createGroup(t, s, "Infrastructure")
		require.NoError(t, s.CreateLocalUser(t.Context(), "alice", "hash"))
		require.NoError(t, s.CreateLocalUser(t.Context(), "bob", "hash"))

		setMembershipErr := s.SetMembership(
			t.Context(),
			"admin",
			id,
			"alice",
			group.Manager,
		)
		require.NoError(t, setMembershipErr)

		setMembershipErr2 := s.SetMembership(
			t.Context(),
			"alice",
			id,
			"bob",
			group.Member,
		)
		require.NoError(t, setMembershipErr2)

		setAdministratorErr := s.SetAdministrator(t.Context(), "alice", "bob", true)
		assert.ErrorIs(t, setAdministratorErr, group.ErrForbidden)
		assert.ErrorIs(t, s.DeleteGroup(t.Context(), "alice", id), group.ErrForbidden)
		require.NoError(t, s.RenameGroup(t.Context(), "alice", id, "Renamed"))
		require.NoError(t, s.SetAdministrator(t.Context(), "admin", "bob", true))

		admin, err := s.IsAdministrator(t.Context(), "bob")
		require.NoError(t, err)
		assert.True(t, admin)
		require.NoError(t, s.SetAdministrator(t.Context(), "admin", "bob", false))

		role, err := s.GroupRole(t.Context(), "bob", id)
		require.NoError(t, err)
		assert.Equal(t, group.Member, role)
	})
}

func TestScopedResources(t *testing.T) {
	t.Parallel()

	t.Run("cross-group identifiers cannot read or modify resources", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		a := createGroup(t, s, "A")
		b := createGroup(t, s, "B")
		require.NoError(t, s.CreateLocalUser(t.Context(), "alice", "hash"))

		setMembershipErr := s.SetMembership(
			t.Context(),
			"admin",
			a,
			"alice",
			group.Member,
		)
		require.NoError(t, setMembershipErr)

		ctx := scoped(t, "alice", a)
		other := scoped(t, "admin", b)
		r := createReceiver(
			t,
			s,
			other,
			signal.Receiver{
				Name: "Private",
				Kind: "webhook",
				Settings: signal.ReceiverSettings{
					URL: "https://private.example",
				},
			},
		)
		m := createSignal(
			t,
			s,
			other,
			signal.SaveRequest{Title: "Private signal", ExpectedEvery: time.Hour},
		)
		require.NoError(t, s.Ping(t.Context(), m.ID, ""))

		records, err := s.Signals(scoped(t, "alice", ""))
		require.NoError(t, err)
		assert.Empty(t, records)

		events, err := s.Events(scoped(t, "alice", ""))
		require.NoError(t, err)
		assert.Empty(t, events)

		_, err = s.Receiver(ctx, r.ID)
		assert.ErrorIs(t, err, signal.ErrUnknown)

		_, saveReceiverErr := s.SaveReceiver(ctx, signal.Receiver{
			ID:   r.ID,
			Name: "Forged",
			Kind: "webhook",
		})
		assert.ErrorIs(t, saveReceiverErr, signal.ErrUnknown)
		assert.ErrorIs(t, s.DeleteReceiver(ctx, r.ID), signal.ErrUnknown)

		_, saveSignalErr := s.SaveSignal(ctx, signal.SaveRequest{
			ID:            m.ID,
			Title:         "Forged",
			ExpectedEvery: time.Hour,
		})
		assert.ErrorIs(t, saveSignalErr, signal.ErrUnknown)
		assert.ErrorIs(t, s.DeleteSignal(ctx, m.ID), signal.ErrUnknown)

		_, saveSignalErr2 := s.SaveSignal(
			ctx,
			signal.SaveRequest{
				Title:         "Invalid association",
				ExpectedEvery: time.Hour,
				Receivers:     []string{r.ID},
			},
		)
		assert.ErrorIs(t, saveSignalErr2, signal.ErrInvalid)

		local := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{Title: "Local", ExpectedEvery: time.Hour},
		)
		_, err = s.db.Exec(
			t.Context(),
			`
INSERT INTO signal_receivers (signal_id, receiver_id)
VALUES ($1, $2)
`,
			local.ID,
			r.ID,
		)
		assert.Error(t, err)
	})

	t.Run("global receiver metadata is usable without exposing settings", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		id := createGroup(t, s, "Infrastructure")
		require.NoError(t, s.CreateLocalUser(t.Context(), "alice", "hash"))

		setMembershipErr := s.SetMembership(
			t.Context(),
			"admin",
			id,
			"alice",
			group.Member,
		)
		require.NoError(t, setMembershipErr)

		global := globalScope(t, "admin")
		r := createReceiver(
			t,
			s,
			global,
			signal.Receiver{
				Name:        "Central",
				Description: "Operations",
				Kind:        "webhook",
				Settings: signal.ReceiverSettings{
					URL: "https://private.example",
					Headers: map[string]string{
						"Authorization": "secret",
					},
				},
			},
		)
		ctx := scoped(t, "alice", id)
		list, err := s.Receivers(ctx)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, r.ID, list[0].ID)
		assert.Equal(t, "Central", list[0].Name)
		assert.Empty(t, list[0].GroupID)
		assert.False(t, list[0].CanEdit)

		_, err = s.Receiver(ctx, r.ID)
		assert.ErrorIs(t, err, signal.ErrUnknown)

		_, err = s.Receiver(globalScope(t, "alice"), r.ID)
		assert.ErrorIs(t, err, group.ErrForbidden)

		_, saveReceiverErr := s.SaveReceiver(ctx, signal.Receiver{
			ID:   r.ID,
			Name: "Forged",
			Kind: "webhook",
		})
		assert.ErrorIs(t, saveReceiverErr, signal.ErrUnknown)
		assert.ErrorIs(t, s.DeleteReceiver(ctx, r.ID), signal.ErrUnknown)

		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{
				Title:         "Backup",
				ExpectedEvery: time.Hour,
				Receivers:     []string{r.ID},
			},
		)

		assert.Equal(t, []string{r.ID}, m.Receivers)

		saved, err := s.Receiver(global, r.ID)
		require.NoError(t, err)
		assert.Equal(t, "https://private.example", saved.Settings.URL)
		assert.Empty(t, saved.Settings.SigningKey)
	})
}

func TestMoveSignal(t *testing.T) {
	t.Parallel()

	t.Run("preserves slug token state history and global assignments", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		a := createGroup(t, s, "A")
		b := createGroup(t, s, "B")
		old := scoped(t, "admin", a)
		next := scoped(t, "admin", b)
		local := createReceiver(t, s, old, signal.Receiver{Name: "Old", Kind: "webhook"})
		destination := createReceiver(
			t,
			s,
			next,
			signal.Receiver{Name: "New", Kind: "webhook"},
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
		token, err := security.Generate()
		require.NoError(t, err)

		m := createSignal(
			t,
			s,
			old,
			signal.SaveRequest{
				Title:         "Backup",
				Secure:        true,
				PingTokenHash: security.Digest(token),
				ExpectedEvery: time.Hour,
				Receivers:     []string{local.ID, global.ID},
			},
		)
		require.NoError(t, s.Ping(t.Context(), m.ID, token))

		_, err = s.db.Exec(
			t.Context(),
			`
UPDATE signal_state
SET last_ping = now() - interval '2 hours'
WHERE id = $1
`,
			m.ID,
		)
		require.NoError(t, err)
		requireMarkMissing(t, s, t.Context())

		before, err := s.Events(old)
		require.NoError(t, err)

		moveSignalErr := s.MoveSignal(
			t.Context(),
			"admin",
			a,
			b,
			m.ID,
			[]string{local.ID},
		)
		assert.ErrorIs(t, moveSignalErr, signal.ErrInvalid)

		moveSignalErr2 := s.MoveSignal(
			t.Context(),
			"admin",
			a,
			b,
			m.ID,
			[]string{destination.ID},
		)
		require.NoError(t, moveSignalErr2)

		source, err := s.Signals(old)
		require.NoError(t, err)
		assert.Empty(t, source)

		records, err := s.Signals(next)
		require.NoError(t, err)
		require.Len(t, records, 1)

		moved := records[0]

		assert.Equal(t, m.ID, moved.ID)
		assert.Equal(t, b, moved.GroupID)
		assert.Equal(t, signal.Missing, moved.Status)
		assert.Equal(t, m.Schedule, moved.Schedule)
		assert.True(t, moved.Secure)
		assert.ElementsMatch(t, []string{global.ID, destination.ID}, moved.Receivers)

		after, err := s.Events(next)
		require.NoError(t, err)
		assert.Len(t, after, len(before))

		var queued []string
		scanErr := s.db.QueryRow(t.Context(), `
SELECT array_agg(receiver_id ORDER BY receiver_id)
FROM deliveries
`).Scan(&queued)
		require.NoError(t, scanErr)
		assert.Equal(t, []string{global.ID}, queued)
		assert.ErrorIs(t, s.Ping(t.Context(), m.ID, ""), signal.ErrUnauthorized)
		require.NoError(t, s.Ping(t.Context(), m.ID, token))

		records, err = s.Signals(next)
		require.NoError(t, err)
		require.Len(t, records, 1)
		assert.Equal(t, signal.Active, records[0].Status)
	})

	t.Run("requires manager access to both groups", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		a := createGroup(t, s, "A")
		b := createGroup(t, s, "B")
		require.NoError(t, s.CreateLocalUser(t.Context(), "alice", "hash"))

		setMembershipErr := s.SetMembership(
			t.Context(),
			"admin",
			a,
			"alice",
			group.Manager,
		)
		require.NoError(t, setMembershipErr)

		setMembershipErr2 := s.SetMembership(
			t.Context(),
			"admin",
			b,
			"alice",
			group.Member,
		)
		require.NoError(t, setMembershipErr2)

		m := createSignal(
			t,
			s,
			scoped(t, "alice", a),
			signal.SaveRequest{
				Title:         "Backup",
				ExpectedEvery: time.Hour,
			},
		)
		moveSignalErr := s.MoveSignal(
			t.Context(),
			"alice",
			a,
			b,
			m.ID,
			nil,
		)
		assert.ErrorIs(t, moveSignalErr, group.ErrForbidden)

		setMembershipErr3 := s.SetMembership(
			t.Context(),
			"admin",
			b,
			"alice",
			group.Manager,
		)
		require.NoError(t, setMembershipErr3)

		moveSignalErr2 := s.MoveSignal(
			t.Context(),
			"alice",
			a,
			b,
			m.ID,
			nil,
		)
		assert.NoError(t, moveSignalErr2)
	})
}

func TestPingAliasAfterTransfer(t *testing.T) {
	t.Parallel()

	t.Run("both addresses require the same token after transfer", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		a := createGroup(t, s, "A")
		b := createGroup(t, s, "B")
		token, err := security.Generate()
		require.NoError(t, err)

		m := createSignal(
			t,
			s,
			scoped(t, "admin", a),
			signal.SaveRequest{
				Title:         "Backup",
				PingAlias:     "backup",
				ExpectedEvery: time.Hour,
				Secure:        true,
				PingTokenHash: security.Digest(token),
			},
		)
		moveSignalErr := s.MoveSignal(
			t.Context(),
			"admin",
			a,
			b,
			m.ID,
			nil,
		)
		require.NoError(t, moveSignalErr)
		assert.ErrorIs(t, s.Ping(t.Context(), m.ID, ""), signal.ErrUnauthorized)
		assert.ErrorIs(t, s.Ping(t.Context(), m.PingAlias, ""), signal.ErrUnauthorized)
		require.NoError(t, s.Ping(t.Context(), m.ID, token))
		require.NoError(t, s.Ping(t.Context(), m.PingAlias, token))

		moved, err := s.Signals(scoped(t, "admin", b))
		require.NoError(t, err)
		require.Len(t, moved, 1)
		assert.Equal(t, m.ID, moved[0].ID)
		assert.Equal(t, m.PingAlias, moved[0].PingAlias)
	})
}

func TestGroupSlugs(t *testing.T) {
	t.Parallel()

	t.Run("unique suggestions and renames preserve identity", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		first := createGroup(t, s, "Home Infrastructure")
		second := createGroup(t, s, "Home-Infrastructure")
		g, err := s.Group(ctx, "admin", first)
		require.NoError(t, err)
		assert.Equal(t, "home-infrastructure", g.Slug)
		g2, err := s.Group(ctx, "admin", second)
		require.NoError(t, err)
		assert.Equal(t, "home-infrastructure-2", g2.Slug)
		require.NoError(t, s.RenameGroup(ctx, "admin", first, "Renamed"))
		g, err = s.GroupByPath(ctx, "admin", "home-infrastructure")
		require.NoError(t, err)
		assert.Equal(t, first, g.ID)
		assert.Equal(t, "Renamed", g.Name)
		legacy, err := s.GroupByPath(ctx, "admin", first)
		require.NoError(t, err)
		assert.Equal(t, g, legacy)
		_, err = s.Group(ctx, "admin", "home-infrastructure")
		assert.ErrorIs(t, err, group.ErrNotFound)
		_, err = s.GroupByPath(ctx, "admin", "renamed")
		assert.ErrorIs(t, err, group.ErrNotFound)
		require.NoError(t, s.CreateLocalUser(ctx, "alice", "hash"))
		_, err = s.GroupByPath(ctx, "alice", "home-infrastructure")
		assert.ErrorIs(t, err, group.ErrNotFound)
		require.NoError(t, s.SetMembership(ctx, "admin", first, "alice", group.Viewer))
		visible, err := s.GroupByPath(ctx, "alice", "home-infrastructure")
		require.NoError(t, err)
		assert.Equal(t, group.Viewer, visible.Role)
	})
}
