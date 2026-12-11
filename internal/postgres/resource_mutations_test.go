package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/configuration"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSharedSignalMutationSchedule(t *testing.T) {
	t.Parallel()

	t.Run("ordinary edits preserve deadlines and still allow explicit arming", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Jobs"))
		m := signal.Record{
			Title: "Backup",
			Schedule: signal.Schedule{
				Cron:     "0 2 * * *",
				Timezone: "UTC",
			},
		}
		m.ID = createSignal(t, s, ctx, m).ID
		due, baseline := readMutationSchedule(t, s, ctx, m.ID)
		require.Nil(t, due)
		require.Nil(t, baseline)

		m.StartImmediately = true
		_, err := s.SaveSignal(ctx, m)
		require.NoError(t, err)
		assertMutationCronDue(t, s, ctx, m.ID, m.Schedule)

		// A persisted deadline is operational state, not a value to reconstruct on metadata edits.
		original := setMutationCronDue(t, s, ctx, m.ID)
		m.Title = "Renamed backup"
		_, err = s.SaveSignal(ctx, m)
		require.NoError(t, err)
		due, _ = readMutationSchedule(t, s, ctx, m.ID)
		require.NotNil(t, due)
		assert.True(t, original.Equal(*due))

		m.Cron = "30 3 * * *"
		_, err = s.SaveSignal(ctx, m)
		require.NoError(t, err)
		assertMutationCronDue(t, s, ctx, m.ID, m.Schedule)

		m.Schedule = signal.Schedule{ExpectedEvery: time.Hour}
		_, err = s.SaveSignal(ctx, m)
		require.NoError(t, err)
		due, baseline = readMutationSchedule(t, s, ctx, m.ID)
		assert.Nil(t, due)
		assert.NotNil(t, baseline)
	})

	t.Run("configuration edits share the same deadline rules", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		cfg := resourceConfiguration(1)
		cfg.Signals[0].Spec.Schedule = configuration.Schedule{Cron: "0 2 * * *", Timezone: "UTC"}
		_, err := s.ReconcileConfiguration(t.Context(), cfg)
		require.NoError(t, err)
		groups, err := s.Groups(t.Context(), "admin")
		require.NoError(t, err)
		require.Len(t, groups, 1)
		ctx := scoped(t, "admin", groups[0].ID)
		records, err := s.Signals(ctx)
		require.NoError(t, err)
		require.Len(t, records, 1)
		m := records[0]
		assertMutationCronDue(t, s, ctx, m.ID, m.Schedule)

		original := setMutationCronDue(t, s, ctx, m.ID)
		cfg.Revision++
		cfg.Signals[0].Spec.Title = "Renamed backup"
		_, err = s.ReconcileConfiguration(t.Context(), cfg)
		require.NoError(t, err)
		due, _ := readMutationSchedule(t, s, ctx, m.ID)
		require.NotNil(t, due)
		assert.True(t, original.Equal(*due))

		cfg.Revision++
		cfg.Signals[0].Spec.Schedule.Cron = "30 3 * * *"
		_, err = s.ReconcileConfiguration(t.Context(), cfg)
		require.NoError(t, err)
		m, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assertMutationCronDue(t, s, ctx, m.ID, m.Schedule)

		cfg.Revision++
		cfg.Signals[0].Spec.Schedule = configuration.Schedule{Every: "1h"}
		_, err = s.ReconcileConfiguration(t.Context(), cfg)
		require.NoError(t, err)
		due, baseline := readMutationSchedule(t, s, ctx, m.ID)
		assert.Nil(t, due)
		assert.NotNil(t, baseline)
	})
}

func TestSharedResourceMutationAdoption(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	id := createGroup(t, s, "Original group")
	ctx := scoped(t, "admin", id)
	beforeGroup, err := s.Group(ctx, "admin", id)
	require.NoError(t, err)

	require.NoError(t, s.CreateSecret(ctx, secret.Input{Name: "hook", Source: secret.Encrypted, Value: "original"}))
	require.NoError(t, s.RotateSecret(ctx, "hook", "rotated"))
	require.NoError(t, s.CreateSecret(ctx, secret.Input{Name: "old", Source: secret.Encrypted, Value: "old"}))
	var secretID string
	require.NoError(t, s.db.QueryRow(ctx, `SELECT id FROM secrets WHERE group_id = $1 AND name = 'hook'`, id).Scan(&secretID))

	r := createReceiver(t, s, ctx, signal.Receiver{
		Name: "Original receiver",
		Kind: signal.ReceiverWebhook,
		Settings: signal.ReceiverSettings{
			URL:    "${old}",
			Method: "POST",
		},
	})
	m := createSignal(t, s, ctx, signal.Record{
		Title: "Original signal",
		Schedule: signal.Schedule{
			ExpectedEvery: time.Hour,
			GracePeriod:   5 * time.Minute,
		},
		Receivers:         []string{r.ID},
		DisabledReceivers: []string{r.ID},
	})

	cfg := resourceConfiguration(1)
	cfg.Groups[0].AdoptID = id
	cfg.Secrets[0].Adopt = true
	cfg.Receivers[0].AdoptID = r.ID
	cfg.Signals[0].AdoptID = m.ID

	// Adoption is still atomic when a shared receiver write rejects an unknown dependency.
	cfg.Receivers[0].Spec.Settings.URL = "${unknown}"
	_, err = s.ReconcileConfiguration(t.Context(), cfg)
	require.Error(t, err)
	g, err := s.Group(ctx, "admin", id)
	require.NoError(t, err)
	assert.False(t, g.Managed)
	assert.Equal(t, beforeGroup.Name, g.Name)
	value, err := s.SecretValue(ctx, "hook")
	require.NoError(t, err)
	assert.Equal(t, "rotated", value)

	cfg.Receivers[0].Spec.Settings.URL = "${hook}"
	result, err := s.ReconcileConfiguration(t.Context(), cfg)
	require.NoError(t, err)
	assert.Equal(t, 4, result.Updated)
	assert.Zero(t, result.Created)

	g, err = s.Group(ctx, "admin", id)
	require.NoError(t, err)
	assert.True(t, g.Managed)
	assert.Equal(t, beforeGroup.Slug, g.Slug)
	assert.Equal(t, cfg.Groups[0].Spec.Name, g.Name)

	var adoptedSecretID string
	require.NoError(t, s.db.QueryRow(ctx, `SELECT id FROM secrets WHERE group_id = $1 AND name = 'hook'`, id).Scan(&adoptedSecretID))
	assert.Equal(t, secretID, adoptedSecretID)
	entry, err := s.SecretMetadata(ctx, "hook")
	require.NoError(t, err)
	assert.True(t, entry.Managed)
	assert.Equal(t, secret.Environment, entry.Source)
	value, err = s.SecretValue(ctx, "hook")
	require.NoError(t, err)
	assert.Equal(t, cfg.Secrets[0].Spec.Binding, value)
	// The receiver replacement removed its old dependency, permitting ordinary deletion.
	require.NoError(t, s.DeleteSecret(ctx, "old"))

	receiver, err := s.Receiver(ctx, r.ID)
	require.NoError(t, err)
	assert.True(t, receiver.Managed)
	assert.Equal(t, r.Slug, receiver.Slug)
	assert.Equal(t, "${hook}", receiver.Settings.URL)

	after, err := s.Signal(ctx, m.ID)
	require.NoError(t, err)
	assert.True(t, after.Managed)
	assert.Equal(t, m.Slug, after.Slug)
	assert.Equal(t, m.DisabledReceivers, after.DisabledReceivers)
	assert.Equal(t, m.Receivers, after.Receivers)
	// The YAML start-immediately setting does not arm an adopted waiting signal.
	assert.Nil(t, after.NextExpected)
	_, baseline := readMutationSchedule(t, s, ctx, m.ID)
	assert.Nil(t, baseline)

	_, err = s.SaveSignal(ctx, after)
	require.ErrorIs(t, err, group.ErrManaged)
	_, err = s.SaveReceiver(ctx, receiver)
	require.ErrorIs(t, err, group.ErrManaged)
	require.ErrorIs(t, s.RotateSecret(ctx, "hook", "ECHO__SECRET_OTHER"), group.ErrManaged)
	require.ErrorIs(t, s.RenameGroup(ctx, "admin", id, "Other"), group.ErrManaged)
}

func TestSharedSignalMutationAssignments(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Jobs"))
	r := createReceiver(t, s, ctx, signal.Receiver{
		Name:     "Ops",
		Kind:     signal.ReceiverWebhook,
		Settings: signal.ReceiverSettings{URL: "https://example.invalid/notify", Method: "POST"},
	})
	m := createSignal(t, s, ctx, signal.Record{
		Title:     "Backup",
		Schedule:  signal.Schedule{ExpectedEvery: time.Hour},
		Receivers: []string{r.ID},
	})
	require.NoError(t, s.Fail(ctx, m.ID, ""))
	claim, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.NotNil(t, claim)

	m.DisabledReceivers = []string{r.ID}
	_, err = s.SaveSignal(ctx, m)
	require.NoError(t, err)
	after, err := s.Signal(ctx, m.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{r.ID}, after.DisabledReceivers)
	var pending int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM deliveries`).Scan(&pending))
	assert.Zero(t, pending)
	result, err := s.CompleteDelivery(ctx, claim, nil)
	require.NoError(t, err)
	assert.False(t, result.Attempted)

	m.DisabledReceivers = nil
	_, err = s.SaveSignal(ctx, m)
	require.NoError(t, err)
	after, err = s.Signal(ctx, m.ID)
	require.NoError(t, err)
	assert.Empty(t, after.DisabledReceivers)
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM deliveries`).Scan(&pending))
	assert.Zero(t, pending)
}

func TestSharedConfigurationMutationAssignments(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	cfg := resourceConfiguration(1)
	cfg.Receivers[0].Spec.Settings.URL = "https://example.invalid/notify"
	_, err := s.ReconcileConfiguration(t.Context(), cfg)
	require.NoError(t, err)
	groups, err := s.Groups(t.Context(), "admin")
	require.NoError(t, err)
	require.Len(t, groups, 1)
	ctx := scoped(t, "admin", groups[0].ID)
	records, err := s.Signals(ctx)
	require.NoError(t, err)
	require.Len(t, records, 1)
	m := records[0]

	require.NoError(t, s.Fail(ctx, m.ID, ""))
	claim, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.NotNil(t, claim)

	cfg.Revision++
	cfg.Signals[0].Spec.Receivers = nil
	_, err = s.ReconcileConfiguration(ctx, cfg)
	require.NoError(t, err)
	after, err := s.Signal(ctx, m.ID)
	require.NoError(t, err)
	assert.Empty(t, after.Receivers)
	assert.Equal(t, signal.Missing, after.Status)

	result, err := s.CompleteDelivery(ctx, claim, nil)
	require.NoError(t, err)
	assert.False(t, result.Attempted)
	var pending, cancelled int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT (SELECT count(*) FROM deliveries),
       (SELECT count(*) FROM notification_deliveries WHERE status = 'cancelled')
`).Scan(&pending, &cancelled))
	assert.Zero(t, pending)
	assert.Equal(t, 1, cancelled)

	cfg.Revision++
	cfg.Signals[0].Spec.Receivers = []string{"operations"}
	_, err = s.ReconcileConfiguration(ctx, cfg)
	require.NoError(t, err)
	after, err = s.Signal(ctx, m.ID)
	require.NoError(t, err)
	assert.Equal(t, m.Receivers, after.Receivers)
	assert.Empty(t, after.DisabledReceivers)
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM deliveries`).Scan(&pending))
	assert.Zero(t, pending)
}

// readMutationSchedule reads the persisted cron deadline and schedule baseline without deriving health.
func readMutationSchedule(t *testing.T, s *Store, ctx context.Context, id string) (*time.Time, *time.Time) {
	t.Helper()

	var due, baseline *time.Time
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT cron_due, coalesce(schedule_anchor, last_ping, armed_at)
FROM signals WHERE id = $1
`, id).Scan(&due, &baseline))
	return due, baseline
}

// setMutationCronDue makes deadline preservation distinguishable from recalculation in a deterministic test.
func setMutationCronDue(t *testing.T, s *Store, ctx context.Context, id string) time.Time {
	t.Helper()

	due := time.Date(2030, time.January, 1, 12, 0, 0, 0, time.UTC)
	_, err := s.db.Exec(ctx, `UPDATE signals SET cron_due = $2 WHERE id = $1`, id, due)
	require.NoError(t, err)
	return due
}

// assertMutationCronDue compares the persisted deadline with the current schedule and baseline.
func assertMutationCronDue(t *testing.T, s *Store, ctx context.Context, id string, schedule signal.Schedule) {
	t.Helper()

	due, baseline := readMutationSchedule(t, s, ctx, id)
	require.NotNil(t, due)
	require.NotNil(t, baseline)
	expected, err := schedule.NextCron(*baseline)
	require.NoError(t, err)
	assert.True(t, expected.Equal(*due))
}
