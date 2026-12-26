package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/require"
)

func TestGroupQuotas(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	s.SetGroupQuotas(group.Quotas{Signals: 1, Receivers: 1, Secrets: 1})
	source := createGroup(t, s, "Source")
	target := createGroup(t, s, "Target")
	ctx := scoped(t, "admin", source)
	first := createSignal(t, s, ctx, signal.SaveRequest{Title: "First", ExpectedEvery: time.Hour})
	second := createSignal(t, s, scoped(t, "admin", target), signal.SaveRequest{Title: "Second", ExpectedEvery: time.Hour})

	_, err := s.SaveSignal(ctx, signal.SaveRequest{Title: "Extra", ExpectedEvery: time.Hour})
	require.ErrorIs(t, err, group.ErrQuota)
	require.ErrorIs(t, s.MoveSignal(ctx, "admin", target, source, second.ID, nil), group.ErrQuota)
	first.Title = "Edited"
	_, err = s.SaveSignal(ctx, replacementRequest(first))
	require.NoError(t, err)

	createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: "webhook"})
	_, err = s.SaveReceiver(ctx, signal.Receiver{Name: "Extra", Kind: "webhook"})
	require.ErrorIs(t, err, group.ErrQuota)
	require.NoError(t, s.CreateSecret(ctx, secret.Input{Name: "token", Source: secret.Encrypted, Value: "first"}))
	require.ErrorIs(t, s.CreateSecret(ctx, secret.Input{Name: "other", Source: secret.Encrypted, Value: "next"}), group.ErrQuota)
}
