package endpoint

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSignalAPIInput(t *testing.T) {
	t.Parallel()

	t.Run("valid interval and hashed ping credential", func(t *testing.T) {
		t.Parallel()

		i := signalInput{
			Title:       "Backup",
			Every:       "24h",
			GracePeriod: "30m",
			Secure:      true,
			PingToken:   strings.Repeat("a", 43),
		}
		r, err := i.record("")
		require.NoError(t, err)
		assert.Equal(t, 24*time.Hour, r.ExpectedEvery)
		assert.Equal(t, security.Digest(i.PingToken), r.PingTokenHash)

		encoded, err := json.Marshal(signalView(r))
		require.NoError(t, err)
		assert.NotContains(t, string(encoded), i.PingToken)
		assert.NotContains(t, string(encoded), "ping_token")
	})

	t.Run("description and labels round trip", func(t *testing.T) {
		t.Parallel()

		var input signalInput
		decodeErr := json.Unmarshal(
			[]byte(`{"title":"Backup","every":"24h","description":"Daily backup","labels":{"service":"postgresql"}}`),
			&input,
		)
		require.NoError(t, decodeErr)

		record, err := input.record("")
		require.NoError(t, err)
		assert.Equal(t, "Daily backup", record.Description)
		assert.Equal(t, signal.Labels{"service": "postgresql"}, record.Labels)

		view := signalView(record)

		assert.Equal(t, record.Description, view.Description)
		assert.Equal(t, record.Labels, view.Labels)
		assert.Equal(t, signal.Labels{}, signalView(signal.Record{}).Labels)
	})

	t.Run("maximum runtime round trip", func(t *testing.T) {
		t.Parallel()

		var input signalInput
		require.NoError(t, json.Unmarshal([]byte(`{"title":"Backup","every":"24h","max_runtime":"2h"}`), &input))

		record, err := input.record("")
		require.NoError(t, err)
		assert.Equal(t, 2*time.Hour, record.MaxRuntime)
		assert.Equal(t, "2h0m0s", signalView(record).MaxRuntime)
	})

	t.Run("failure messages setting round trip", func(t *testing.T) {
		t.Parallel()
		var input signalInput
		require.NoError(t, json.Unmarshal([]byte(`{"title":"Backup","every":"24h","failure_messages":true}`), &input))
		record, err := input.record("")
		require.NoError(t, err)
		assert.True(t, record.FailureMessages)
		assert.True(t, signalView(record).FailureMessages)
	})

	t.Run("negative maximum runtime is invalid", func(t *testing.T) {
		t.Parallel()

		_, err := (signalInput{
			Title:      "Backup",
			Every:      "24h",
			MaxRuntime: "-1s",
		}).record("")
		assert.ErrorIs(t, err, signal.ErrInvalid)
	})

	t.Run("cron excludes interval", func(t *testing.T) {
		t.Parallel()

		_, err := (signalInput{
			Title: "Backup",
			Cron:  "0 2 * * *",
			Every: "24h",
		}).record("")
		assert.ErrorIs(t, err, signal.ErrInvalid)
	})
}

func TestSignalView(t *testing.T) {
	t.Parallel()

	t.Run("preserves interval response contract", func(t *testing.T) {
		t.Parallel()

		record := signal.Record{
			ID:                "id",
			GroupID:           "group",
			Title:             "Backup",
			Description:       "Daily backup",
			Labels:            signal.Labels{"environment": "production"},
			PingAlias:         "backup",
			Status:            signal.Active,
			Secure:            true,
			PingTokenHash:     []byte("private"),
			Receivers:         []string{"receiver"},
			DisabledReceivers: []string{"receiver"},

			ExpectedEvery: 24 * time.Hour,
			GracePeriod:   30 * time.Minute,
		}
		encoded, err := json.Marshal(signalView(record))
		require.NoError(t, err)

		expectedJSON := `{"id":"id","group_id":"group","title":"Backup","description":"Daily backup","labels":{"environment":"production"},"ping_alias":"backup","ping_path":"/ping/backup","permanent_ping_path":"/ping/id","every":"24h0m0s","cron":"","timezone":"","grace_period":"30m0s","max_runtime":"0s","failure_messages":false,"last_ping":null,"status":"active","secure":true,"receiver_ids":["receiver"],"disabled_receiver_ids":["receiver"]}`
		assert.JSONEq(t, expectedJSON, string(encoded))
	})

	t.Run("preserves cron response contract and empty labels", func(t *testing.T) {
		t.Parallel()

		record := signal.Record{
			ID:       "id",
			Cron:     "0 8 * * 1",
			Timezone: "UTC",
		}
		encoded, err := json.Marshal(signalView(record))
		require.NoError(t, err)

		expectedJSON := `{"id":"id","group_id":"","title":"","description":"","labels":{},"ping_alias":"","ping_path":"/ping/id","permanent_ping_path":"/ping/id","every":"","cron":"0 8 * * 1","timezone":"UTC","grace_period":"0s","max_runtime":"0s","failure_messages":false,"last_ping":null,"status":"","secure":false,"receiver_ids":null,"disabled_receiver_ids":[]}`
		assert.JSONEq(t, expectedJSON, string(encoded))
	})
}

func TestEventView(t *testing.T) {
	t.Parallel()

	t.Run("exposes public history only", func(t *testing.T) {
		t.Parallel()

		event := signal.Event{
			SignalID:   "id",
			Kind:       "restored",
			Title:      "Backup",
			GroupName:  "group",
			DeliveryID: "internal",
			At:         time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC),
		}
		encoded, err := json.Marshal(eventView(event))
		require.NoError(t, err)

		expectedJSON := `{"signal_id":"id","kind":"restored","at":"2026-12-06T08:00:00Z","title":"Backup"}`
		assert.JSONEq(t, expectedJSON, string(encoded))
	})
}

// assignmentFixture captures the requested receiver update without changing other signal fields.
type assignmentFixture struct {
	// Operations supplies the remaining application methods.
	signal.Operations
	// id is the affected signal.
	id string
	// receiver is the affected receiver.
	receiver string
	// enabled is the explicitly requested state.
	enabled bool
}

func (f *assignmentFixture) SetSignalReceiverEnabled(_ context.Context, id, receiver string, enabled bool) error {
	f.id, f.receiver, f.enabled = id, receiver, enabled
	return nil
}

func TestSetSignalReceiverEnabled(t *testing.T) {
	t.Parallel()

	t.Run("false is an explicit update", func(t *testing.T) {
		t.Parallel()
		fixture := &assignmentFixture{enabled: true}
		request := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"enabled":false}`))
		request.Header.Set("Content-Type", "application/json")
		request.SetPathValue("id", "signal")
		request.SetPathValue("receiver", "receiver")
		w := httptest.NewRecorder()
		API{Signals: fixture, Logger: slog.Default()}.SetSignalReceiverEnabled(w, request)
		require.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, "signal", fixture.id)
		assert.Equal(t, "receiver", fixture.receiver)
		assert.False(t, fixture.enabled)
	})

	t.Run("missing enabled is rejected", func(t *testing.T) {
		t.Parallel()
		request := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{}`))
		request.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		API{Logger: slog.Default()}.SetSignalReceiverEnabled(w, request)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}
