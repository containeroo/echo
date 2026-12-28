package postgres

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFailureLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("waiting interval signal fails immediately and restores", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Failure"))
		r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: "webhook"})
		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{
				Title:         "Backup",
				Description:   "Nightly backup",
				Labels:        signal.Labels{"service": "database"},
				ExpectedEvery: time.Hour,
				GracePeriod:   time.Hour,
				Receivers:     []string{r.ID},
			},
		)

		require.Equal(t, signal.Waiting, m.Status)
		require.NoError(t, s.Fail(ctx, m.ID, ""))
		require.NoError(t, s.Fail(ctx, m.ID, ""))
		requireMarkMissing(t, s, ctx)

		records, err := s.Signals(ctx)
		require.NoError(t, err)
		require.Len(t, records, 1)
		assert.Equal(t, signal.Missing, records[0].Status)
		assert.Nil(t, records[0].LastPing)
		require.NoError(t, s.Ping(ctx, m.ID, ""))

		records, err = s.Signals(ctx)
		require.NoError(t, err)
		require.Len(t, records, 1)
		assert.Equal(t, signal.Active, records[0].Status)
		assert.NotNil(t, records[0].LastPing)
		assert.Equal(
			t,
			[]string{"missing", "restored"},
			failureEventKinds(
				t,
				s,
				ctx,
				m.ID,
			),
		)

		var kinds []string
		for {
			result, err := signal.DeliverNext(ctx, s, func(_ context.Context, _ signal.Receiver, e signal.Event) error {
				assert.Equal(t, m.Description, e.Description)
				assert.Equal(t, m.Labels, e.Labels)

				kinds = append(kinds, string(e.Kind))
				return nil
			})
			require.NoError(t, err)
			require.NoError(t, result.Failure)
			if !result.Attempted {
				break
			}
		}

		assert.Equal(t, []string{"missing", "restored"}, kinds)
	})

	t.Run("active signal preserves last ping and enforces receiver preferences", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Failure"))
		missing := createReceiver(
			t,
			s,
			ctx,
			signal.Receiver{
				Name:         "Missing only",
				Kind:         "webhook",
				SkipRestored: true,
			},
		)
		restored := createReceiver(
			t,
			s,
			ctx,
			signal.Receiver{
				Name:        "Restored only",
				Kind:        "webhook",
				SkipMissing: true,
			},
		)
		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{
				Title:         "Backup",
				PingAlias:     "backup",
				ExpectedEvery: time.Hour,
				Receivers:     []string{missing.ID, restored.ID},
			},
		)
		require.NoError(t, s.Ping(ctx, m.ID, ""))

		before, err := s.Signals(ctx)
		require.NoError(t, err)
		require.Len(t, before, 1)
		require.NotNil(t, before[0].LastPing)
		require.NoError(t, s.Fail(ctx, m.PingAlias, ""))
		require.NoError(t, s.Fail(ctx, m.ID, ""))

		after, err := s.Signals(ctx)
		require.NoError(t, err)
		require.Len(t, after, 1)
		assert.Equal(t, signal.Missing, after[0].Status)
		assert.Equal(t, before[0].LastPing, after[0].LastPing)
		require.NoError(t, s.Ping(ctx, m.PingAlias, ""))
		assert.Equal(
			t,
			[]string{"ping", "missing", "restored"},
			failureEventKinds(
				t,
				s,
				ctx,
				m.ID,
			),
		)

		got := map[string][]string{}
		for {
			result, err := signal.DeliverNext(ctx, s, func(_ context.Context, r signal.Receiver, e signal.Event) error {
				got[r.ID] = append(got[r.ID], string(e.Kind))
				return nil
			})
			require.NoError(t, err)
			require.NoError(t, result.Failure)
			if !result.Attempted {
				break
			}
		}
		expected := map[string][]string{missing.ID: {"missing"}, restored.ID: {"restored"}}
		assert.Equal(t, expected, got)
	})

	t.Run("secured waiting cron signal requires token and recovers", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Cron"))
		token, err := security.Generate()
		require.NoError(t, err)

		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{
				Title:         "Cron",
				PingAlias:     "cron-job",
				Secure:        true,
				PingTokenHash: security.Digest(token),
				Cron:          "0 8 * * 1",
				Timezone:      "Europe/Zurich",
				GracePeriod:   time.Minute,
			},
		)
		assert.ErrorIs(t, s.Fail(ctx, "unknown", token), signal.ErrUnknown)
		assert.ErrorIs(t, s.Fail(ctx, m.ID, ""), signal.ErrUnauthorized)
		assert.ErrorIs(t, s.Fail(ctx, m.PingAlias, "wrong"), signal.ErrUnauthorized)
		assert.Empty(t, failureEventKinds(t, s, ctx, m.ID))
		require.NoError(t, s.Fail(ctx, m.PingAlias, token))

		records, err := s.Signals(ctx)
		require.NoError(t, err)
		require.Len(t, records, 1)
		assert.Equal(t, signal.Missing, records[0].Status)
		assert.Nil(t, records[0].LastPing)
		require.NoError(t, s.Ping(ctx, m.ID, token))

		var due *time.Time
		scanErr := s.db.QueryRow(
			ctx,
			`
SELECT cron_due
FROM signal_state
WHERE id = $1
`,
			m.ID,
		).Scan(&due)
		require.NoError(t, scanErr)
		require.NotNil(t, due)
		assert.True(t, due.After(time.Now()))
		assert.Equal(
			t,
			[]string{"missing", "restored"},
			failureEventKinds(
				t,
				s,
				ctx,
				m.ID,
			),
		)
	})
}

// failureEventKinds reads the recorded history in transition order.
func failureEventKinds(
	t *testing.T,
	s *Store,
	ctx context.Context,
	id string,
) []string {
	t.Helper()

	var kinds []string
	scanErr := s.db.QueryRow(
		ctx,
		`
SELECT array_agg(kind ORDER BY id)
FROM signal_activity
WHERE signal_id = $1 AND kind IN ('ping', 'missing', 'restored')
`,
		id,
	).Scan(&kinds)
	require.NoError(t, scanErr)
	return kinds
}

func TestPingAlias(t *testing.T) {
	t.Parallel()

	t.Run("both addresses record the same signal", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Backups"))
		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{
				Title:         "Backup",
				PingAlias:     "nightly-backup",
				ExpectedEvery: time.Hour,
			},
		)

		assert.Equal(t, "nightly-backup", m.PingAlias)
		require.NoError(t, s.Ping(t.Context(), m.ID, ""))
		require.NoError(t, s.Ping(t.Context(), m.PingAlias, ""))

		events, err := s.Events(ctx)
		require.NoError(t, err)
		require.Len(t, events, 2)
		assert.Equal(t, m.ID, events[0].SignalID)
		assert.Equal(t, m.ID, events[1].SignalID)
	})

	t.Run("disabling alias keeps the permanent address", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Backups"))
		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{
				Title:         "Backup",
				PingAlias:     "backup",
				ExpectedEvery: time.Hour,
			},
		)
		m.PingAlias = ""
		_, writeErr1 := s.SaveSignal(ctx, replacementRequest(m))
		require.NoError(t, writeErr1)
		assert.ErrorIs(t, s.Ping(t.Context(), "backup", ""), signal.ErrUnknown)
		require.NoError(t, s.Ping(t.Context(), m.ID, ""))
	})
}

func TestReceiverNotificationFiltering(t *testing.T) {
	t.Parallel()

	t.Run("filters queued notifications while preserving signal history", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Ops"))
		both := createReceiver(t, s, ctx, signal.Receiver{Name: "Both", Kind: "webhook"})
		missing := createReceiver(
			t,
			s,
			ctx,
			signal.Receiver{
				Name:         "Missing only",
				Kind:         "webhook",
				SkipRestored: true,
			},
		)
		restored := createReceiver(
			t,
			s,
			globalScope(t, "admin"),
			signal.Receiver{
				Name:        "Restored only",
				Kind:        "email",
				SkipMissing: true,
			},
		)
		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{
				Title:         "Backup",
				ExpectedEvery: time.Minute,
				Receivers: []string{
					both.ID,
					missing.ID,
					restored.ID,
				},
			},
		)
		records, err := s.Signals(ctx)
		require.NoError(t, err)
		require.Len(t, records, 1)
		assert.Equal(t, []signal.ReceiverBadge{
			{
				ID:   both.ID,
				Name: "Both",
				Kind: signal.ReceiverWebhook,
			},
			{
				ID:           missing.ID,
				SkipRestored: true,
				Name:         "Missing only",
				Kind:         signal.ReceiverWebhook,
			},
			{
				ID:          restored.ID,
				SkipMissing: true,
				Name:        "Restored only",
				Kind:        signal.ReceiverEmail,
			},
		}, records[0].ReceiverBadges)
		require.NoError(t, s.Ping(ctx, m.ID, ""))

		_, err = s.db.Exec(
			ctx,
			`
UPDATE signal_state
SET last_ping = now() - interval '2 minutes'
WHERE id = $1
`,
			m.ID,
		)
		require.NoError(t, err)
		requireMarkMissing(t, s, ctx)
		require.NoError(t, s.Ping(ctx, m.ID, ""))

		rows, err := s.db.Query(
			ctx,
			`
SELECT d.receiver_id, e.kind
FROM deliveries d
JOIN signal_events e ON e.id = d.event_id
WHERE e.signal_id = $1
ORDER BY e.id
`,
			m.ID,
		)
		require.NoError(t, err)
		defer rows.Close()
		got := map[string][]string{}
		for rows.Next() {
			var id, kind string
			require.NoError(t, rows.Scan(&id, &kind))

			got[id] = append(got[id], kind)
		}
		require.NoError(t, rows.Err())
		assert.Equal(t, []string{"missing", "restored"}, got[both.ID])
		assert.Equal(t, []string{"missing"}, got[missing.ID])
		assert.Equal(t, []string{"restored"}, got[restored.ID])

		var events []string
		scanErr := s.db.QueryRow(
			ctx,
			`
SELECT array_agg(kind ORDER BY id)
FROM signal_activity
WHERE signal_id = $1 AND kind IN ('ping', 'missing', 'restored')
`,
			m.ID,
		).Scan(&events)
		require.NoError(t, scanErr)
		assert.Equal(t, []string{"ping", "missing", "restored"}, events)
	})
}

func TestSecretDelivery(t *testing.T) {
	t.Parallel()

	t.Run("global delivery resolves the global credential after rotation", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Infra"))
		global := globalScope(t, "admin")
		createSecretErr := s.CreateSecret(
			ctx,
			secret.Input{
				Name:   "token",
				Source: secret.Encrypted,
				Value:  "group-token",
			},
		)
		require.NoError(t, createSecretErr)

		createSecretErr2 := s.CreateSecret(
			global,
			secret.Input{
				Name:   "token",
				Source: secret.Encrypted,
				Value:  "global-old",
			},
		)
		require.NoError(t, createSecretErr2)

		r := createReceiver(
			t,
			s,
			global,
			signal.Receiver{
				Name: "Central",
				Kind: "webhook",
				Settings: signal.ReceiverSettings{
					URL: "https://example.org",
					Headers: map[string]string{
						"Authorization": "Bearer ${token}",
					},
				},
			},
		)
		queueSecretDelivery(t, s, ctx, r.ID)
		require.NoError(t, s.RotateSecret(global, "token", "global-new"))

		result, err := signal.DeliverNext(t.Context(), s, func(_ context.Context, r signal.Receiver, _ signal.Event) error {
			assert.Equal(t, "Bearer global-new", r.Settings.Headers["Authorization"])
			return nil
		})
		require.NoError(t, err)
		assert.True(t, result.Attempted)
		require.NoError(t, result.Failure)
	})

	t.Run("variable secrets track scoped dependencies and rotate before delivery", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Infra"))
		other := scoped(t, "admin", createGroup(t, s, "Other"))
		require.NoError(t, s.CreateSecret(other, secret.Input{Name: "channel", Source: secret.Encrypted, Value: "other"}))
		bodies := make(chan string, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			bodies <- string(body)
			w.WriteHeader(http.StatusNoContent)
		}))
		defer server.Close()
		input := signal.Receiver{
			Name: "Ops",
			Kind: signal.ReceiverWebhook,
			Settings: signal.ReceiverSettings{
				URL:  server.URL,
				Body: `{"channel": {{ .Vars.channel | json }}}`,
				Vars: map[string]string{"channel": "${channel}"},
			},
		}
		_, err := s.SaveReceiver(ctx, input)
		require.ErrorIs(t, err, signal.ErrInvalid)
		require.NoError(t, s.CreateSecret(ctx, secret.Input{Name: "channel", Source: secret.Encrypted, Value: "old"}))
		r := createReceiver(t, s, ctx, input)
		entry, err := s.SecretMetadata(ctx, "channel")
		require.NoError(t, err)
		assert.EqualValues(t, 1, entry.UsedBy)
		require.ErrorIs(t, s.DeleteSecret(ctx, "channel"), secret.ErrInUse)
		queueSecretDelivery(t, s, ctx, r.ID)
		require.NoError(t, s.RotateSecret(ctx, "channel", "new"))
		resolved, err := s.ReceiverForTest(ctx, r.ID)
		require.NoError(t, err)
		assert.Equal(t, "new", resolved.Settings.Vars["channel"])
		result, err := signal.DeliverNext(t.Context(), s, notification.NewSender("test").Send)
		require.NoError(t, err)
		require.True(t, result.Attempted)
		require.NoError(t, result.Failure)
		select {
		case body := <-bodies:
			assert.JSONEq(t, `{"channel":"new"}`, body)
		default:
			t.Fatal("notification was not received")
		}
		saved, err := s.Receiver(ctx, r.ID)
		require.NoError(t, err)
		assert.Equal(t, "${channel}", saved.Settings.Vars["channel"])
		saved.Settings.Vars = nil
		_, err = s.SaveReceiver(ctx, saved)
		require.NoError(t, err)
		require.NoError(t, s.DeleteSecret(ctx, "channel"))
	})

	t.Run("invalid resolved typed variable prevents sends", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Infra"))
		require.NoError(t, s.CreateSecret(ctx, secret.Input{Name: "count", Source: secret.Encrypted, Value: "not-a-number"}))
		r := createReceiver(t, s, ctx, signal.Receiver{
			Name: "Ops",
			Kind: signal.ReceiverWebhook,
			Settings: signal.ReceiverSettings{
				URL:  "https://example.org",
				Vars: map[string]string{"count": "${count}"},
				PresetMetadata: &signal.PresetMetadata{
					Vars: map[string]signal.VariableDefinition{"count": {Type: signal.VariableNumber, Required: true}},
				},
			},
		})
		queueSecretDelivery(t, s, ctx, r.ID)
		result, err := signal.DeliverNext(t.Context(), s, func(_ context.Context, _ signal.Receiver, _ signal.Event) error {
			t.Fatal("invalid resolved variable must not be sent")
			return nil
		})
		require.NoError(t, err)
		assert.True(t, result.Attempted)
		require.Error(t, result.Failure)
		assert.NotContains(t, result.Failure.Error(), "not-a-number")
	})

	t.Run("failed delivery does not reveal resolved credentials", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Infra"))
		createSecretErr := s.CreateSecret(
			ctx,
			secret.Input{
				Name:   "token",
				Source: secret.Encrypted,
				Value:  "private-value",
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
					URL: "https://example.org/${token}",
				},
			},
		)
		queueSecretDelivery(t, s, ctx, r.ID)
		result, err := signal.DeliverNext(t.Context(), s, func(_ context.Context, r signal.Receiver, _ signal.Event) error {
			return errors.New(r.Settings.URL)
		})
		require.NoError(t, err)
		require.Error(t, result.Failure)
		assert.True(t, result.Attempted)
		assert.NotContains(t, result.Failure.Error(), "private-value")
	})

	t.Run("missing external secret never sends a notification", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Infra"))
		createSecretErr := s.CreateSecret(
			ctx,
			secret.Input{
				Name:   "token",
				Source: secret.Environment,
				Value: fmt.Sprintf(
					"ECHO__SECRET__MISSING_%d",
					time.Now().UnixNano(),
				),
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
		queueSecretDelivery(t, s, ctx, r.ID)
		called := false
		result, err := signal.DeliverNext(t.Context(), s, func(context.Context, signal.Receiver, signal.Event) error {
			called = true
			return nil
		})
		require.NoError(t, err)
		require.ErrorIs(t, result.Failure, secret.ErrUnavailable)
		assert.True(t, result.Attempted)
		assert.False(t, called)

		var pending int
		scanErr := s.db.QueryRow(
			t.Context(),
			`
SELECT count(*)
FROM deliveries
WHERE receiver_id = $1
`,
			r.ID,
		).Scan(&pending)
		require.NoError(t, scanErr)
		assert.Equal(t, 1, pending)
	})
}

// queueSecretDelivery creates a missing event for a receiver through the usual signal lifecycle.
func queueSecretDelivery(
	t *testing.T,
	s *Store,
	ctx context.Context,
	id string,
) {
	t.Helper()

	m := createSignal(
		t,
		s,
		ctx,
		signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Minute,
			Receivers:     []string{id},
		},
	)
	require.NoError(t, s.Ping(t.Context(), m.ID, ""))

	_, err := s.db.Exec(
		t.Context(),
		`
UPDATE signal_state
SET last_ping = now() - interval '2 minutes'
WHERE id = $1
`,
		m.ID,
	)
	require.NoError(t, err)
	requireMarkMissing(t, s, t.Context())
}

func TestPingLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("waiting signal becomes active and restores after missing", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Infrastructure"))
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
		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{
				Title:         "Watchdog",
				ExpectedEvery: time.Minute,
				Receivers:     []string{r.ID},
			},
		)

		assert.Equal(t, signal.Waiting, m.Status)
		requireMarkMissing(t, s, ctx)
		require.NoError(t, s.Ping(ctx, m.ID, ""))

		records, err := s.Signals(ctx)
		require.NoError(t, err)
		require.Len(t, records, 1)
		assert.Equal(t, signal.Active, records[0].Status)

		_, err = s.db.Exec(
			ctx,
			`
UPDATE signal_state
SET last_ping = now() - interval '2 minutes'
WHERE id = $1
`,
			m.ID,
		)
		require.NoError(t, err)
		requireMarkMissing(t, s, ctx)
		requireMarkMissing(t, s, ctx)
		require.NoError(t, s.Ping(ctx, m.ID, ""))

		var kinds []string
		for {
			result, err := signal.DeliverNext(ctx, s, func(_ context.Context, r signal.Receiver, e signal.Event) error {
				assert.Equal(t, "https://example.org", r.Settings.URL)
				assert.Equal(t, "Infrastructure", e.GroupName)

				kinds = append(kinds, string(e.Kind))
				return nil
			})
			require.NoError(t, err)
			require.NoError(t, result.Failure)
			if !result.Attempted {
				break
			}
		}

		assert.Equal(t, []string{"missing", "restored"}, kinds)
	})

	t.Run("arm a cron signal without recording a ping", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Jobs"))
		record := signal.SaveRequest{
			Title:       "Weekly",
			Cron:        "0 8 * * 1",
			Timezone:    "Europe/Zurich",
			GracePeriod: time.Minute,
		}
		m := createSignal(t, s, ctx, record)
		var due, lastPing *time.Time
		read := func() {
			scanErr := s.db.QueryRow(
				ctx,
				`
SELECT cron_due, last_ping
FROM signal_state
WHERE id = $1
`,
				m.ID,
			).Scan(
				&due,
				&lastPing,
			)
			require.NoError(t, scanErr)
		}
		read()

		assert.Nil(t, due)

		record.ID = m.ID
		record.StartImmediately = true
		_, writeErr2 := s.SaveSignal(ctx, record)
		require.NoError(t, writeErr2)

		read()

		assert.NotNil(t, due)
		assert.Nil(t, lastPing)

		_, err := s.db.Exec(
			ctx,
			`
UPDATE signal_state
SET cron_due = now() - interval '2 minutes'
WHERE id = $1
`,
			m.ID,
		)
		require.NoError(t, err)
		requireMarkMissing(t, s, ctx)
		require.NoError(t, s.Ping(ctx, m.ID, ""))

		var kinds []string
		scanErr := s.db.QueryRow(
			ctx,
			`
SELECT array_agg(kind ORDER BY id)
FROM signal_activity
WHERE signal_id = $1 AND kind IN ('ping', 'missing', 'restored')
`,
			m.ID,
		).Scan(&kinds)
		require.NoError(t, scanErr)
		assert.Equal(t, []string{"missing", "restored"}, kinds)
	})
}

func TestSignalAuthentication(t *testing.T) {
	t.Parallel()

	t.Run("rejects unauthorized pings and preserves or rotates digest", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Secure"))
		token, err := security.Generate()
		require.NoError(t, err)

		replacement, err := security.Generate()
		require.NoError(t, err)

		record := signal.SaveRequest{
			Title:         "Backup",
			Secure:        true,
			PingTokenHash: security.Digest(token),
			ExpectedEvery: time.Hour,
		}
		m := createSignal(t, s, ctx, record)
		assert.ErrorIs(t, s.Ping(ctx, m.ID, ""), signal.ErrUnauthorized)
		assert.ErrorIs(t, s.Ping(ctx, m.ID, replacement), signal.ErrUnauthorized)

		events, err := s.Events(ctx)
		require.NoError(t, err)
		assert.Empty(t, events)
		require.NoError(t, s.Ping(ctx, m.ID, token))

		duplicate := record
		duplicate.Title = "Duplicate token"
		_, writeErr3 := s.SaveSignal(ctx, duplicate)
		assert.ErrorIs(t, writeErr3, signal.ErrInvalid)

		record.ID = m.ID
		record.PingTokenHash = nil
		_, writeErr4 := s.SaveSignal(ctx, record)
		require.NoError(t, writeErr4)
		require.NoError(t, s.Ping(ctx, m.ID, token))

		record.PingTokenHash = security.Digest(replacement)
		_, writeErr5 := s.SaveSignal(ctx, record)
		require.NoError(t, writeErr5)
		assert.ErrorIs(t, s.Ping(ctx, m.ID, token), signal.ErrUnauthorized)
		require.NoError(t, s.Ping(ctx, m.ID, replacement))

		record.Secure = false
		record.PingTokenHash = nil
		_, writeErr6 := s.SaveSignal(ctx, record)
		require.NoError(t, writeErr6)
		assert.NoError(t, s.Ping(ctx, m.ID, ""))
	})
}

func TestNotificationContext(t *testing.T) {
	t.Parallel()

	t.Run("preserves event schedule and timestamps across later edits and pings", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		groupID := createGroup(t, s, "Context")
		ctx := scoped(t, "admin", groupID)
		r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: "webhook"})
		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{
				Title:         "Backup",
				ExpectedEvery: time.Hour,
				GracePeriod:   time.Minute,
				Receivers:     []string{r.ID},
			},
		)
		require.NoError(t, s.Ping(ctx, m.ID, ""))
		require.NoError(t, s.Fail(ctx, m.ID, ""))
		require.NoError(t, s.Ping(ctx, m.ID, ""))

		m.Schedule = signal.Schedule{
			Cron:        "0 3 * * 6",
			Timezone:    "Europe/Zurich",
			GracePeriod: 2 * time.Minute,
		}
		_, writeErr7 := s.SaveSignal(ctx, replacementRequest(m))
		require.NoError(t, writeErr7)
		require.NoError(t, s.Ping(ctx, m.ID, ""))

		var events []signal.Event
		for {
			result, err := signal.DeliverNext(ctx, s, func(_ context.Context, _ signal.Receiver, event signal.Event) error {
				events = append(events, event)
				return nil
			})
			require.NoError(t, err)
			require.NoError(t, result.Failure)
			if !result.Attempted {
				break
			}
		}

		require.Len(t, events, 2)

		missing, restored := events[0], events[1]

		assert.Equal(t, signal.EventMissing, missing.Kind)
		assert.Equal(t, signal.EventRestored, restored.Kind)
		assert.Equal(t, groupID, missing.GroupID)
		assert.Equal(t, "Explicit failure report", missing.Reason)
		assert.Equal(t, "Successful ping", restored.Reason)
		assert.Empty(t, missing.Cron)
		assert.Empty(t, restored.Cron)
		assert.Equal(t, time.Hour, missing.LateAfter)
		assert.Equal(t, time.Minute, restored.GracePeriod)
		require.NotNil(t, missing.LastPing)
		require.NotNil(t, missing.NextExpected)
		assert.Equal(t, time.Hour, missing.NextExpected.Sub(*missing.LastPing))
		require.NotNil(t, restored.LastPing)
		require.NotNil(t, restored.NextExpected)
		assert.True(t, restored.At.Equal(*restored.LastPing))
		assert.Equal(t, time.Hour, restored.NextExpected.Sub(*restored.LastPing))
		require.NotNil(t, restored.OutageStart)
		assert.True(t, missing.At.Equal(*restored.OutageStart))
		assert.Equal(t, restored.At.Sub(missing.At), restored.Downtime)
	})
}

// requireMarkMissing processes overdue signals and requires a committed transaction.
func requireMarkMissing(t *testing.T, s *Store, ctx context.Context) {
	t.Helper()
	_, err := s.MarkMissing(ctx)
	require.NoError(t, err)
}
