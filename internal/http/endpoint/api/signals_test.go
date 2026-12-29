package api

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
		r, err := i.saveRequest("")
		require.NoError(t, err)
		assert.Equal(t, 24*time.Hour, r.ExpectedEvery)
		assert.Equal(t, security.Digest(i.PingToken), r.PingTokenHash)

		encoded, err := json.Marshal(signalView(signal.Record{Settings: r.Settings}))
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

		record, err := input.saveRequest("")
		require.NoError(t, err)
		assert.Equal(t, "Daily backup", record.Description)
		assert.Equal(t, signal.Labels{"service": "postgresql"}, record.Labels)

		view := signalView(signal.Record{Settings: record.Settings})

		assert.Equal(t, record.Description, view.Description)
		assert.Equal(t, record.Labels, view.Labels)
		assert.Equal(t, signal.Labels{}, signalView(signal.Record{}).Labels)
	})

	t.Run("maximum runtime round trip", func(t *testing.T) {
		t.Parallel()

		var input signalInput
		require.NoError(t, json.Unmarshal([]byte(`{"title":"Backup","every":"24h","max_runtime":"2h"}`), &input))

		record, err := input.saveRequest("")
		require.NoError(t, err)
		assert.Equal(t, 2*time.Hour, record.Limits.MaxRuntime)
		encoded, err := json.Marshal(signalView(signal.Record{Settings: record.Settings}))
		require.NoError(t, err)

		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(encoded, &fields))
		assert.JSONEq(t, `"2h0m0s"`, string(fields["max_runtime"]))
		assert.NotContains(t, fields, "runtime_warning")
	})

	t.Run("failure messages setting round trip", func(t *testing.T) {
		t.Parallel()

		var input signalInput
		require.NoError(t, json.Unmarshal([]byte(`{"title":"Backup","every":"24h","failure_messages":true}`), &input))
		record, err := input.saveRequest("")
		require.NoError(t, err)
		assert.True(t, record.FailureMessages)
		assert.True(t, signalView(signal.Record{Settings: record.Settings}).FailureMessages)
	})

	t.Run("negative maximum runtime is invalid", func(t *testing.T) {
		t.Parallel()

		_, err := (signalInput{
			Title:      "Backup",
			Every:      "24h",
			MaxRuntime: "-1s",
		}).saveRequest("")
		assert.ErrorIs(t, err, signal.ErrInvalid)
	})

	t.Run("cron excludes interval", func(t *testing.T) {
		t.Parallel()

		_, err := (signalInput{
			Title: "Backup",
			Cron:  "0 2 * * *",
			Every: "24h",
		}).saveRequest("")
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
			Receivers:         []string{"receiver"},
			DisabledReceivers: []string{"receiver"},
			ExpectedEvery:     24 * time.Hour,
			GracePeriod:       30 * time.Minute,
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
			SignalID:         "id",
			Kind:             "restored",
			Title:            "Backup",
			GroupName:        "group",
			DeliveryID:       "internal",
			ExecutionSummary: "private summary",
			At:               time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC),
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
	id       string
	receiver string
	enabled  bool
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

// apiSignalFixture exposes scoped signal and event reads and records requested deletion.
type apiSignalFixture struct {
	apiOperations
	rows         []signal.Record
	events       []signal.Event
	id           string
	historyCalls int
	err          error
}

func (f *apiSignalFixture) Signals(context.Context) ([]signal.Record, error) { return f.rows, f.err }

func (f *apiSignalFixture) Signal(_ context.Context, id string) (signal.Record, error) {
	f.id = id
	if len(f.rows) == 0 {
		return signal.Record{}, f.err
	}
	return f.rows[0], f.err
}

func (f *apiSignalFixture) Events(context.Context) ([]signal.Event, error) { return f.events, f.err }

func (f *apiSignalFixture) EventsForSignal(_ context.Context, id string) ([]signal.Event, error) {
	f.id = id
	f.historyCalls++
	return f.events, f.err
}

func (f *apiSignalFixture) DeleteSignal(_ context.Context, id string) error { f.id = id; return f.err }
func TestSignalAPIQueries(t *testing.T) {
	t.Parallel()

	t.Run("list hides credential digest", func(t *testing.T) {
		t.Parallel()
		f := &apiSignalFixture{rows: []signal.Record{{
			ID:     "signal-id",
			Title:  "Backup",
			Secure: true,
		}}}
		w := httptest.NewRecorder()
		API{Signals: f}.ListSignals(w, apiResourceRequest(http.MethodGet, "", "", ""))
		require.Equal(t, http.StatusOK, w.Code)
		var rows []signalResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &rows))
		require.Len(t, rows, 1)
		assert.Equal(t, "signal-id", rows[0].ID)
		assert.NotContains(t, w.Body.String(), "ping_token")
	})

	t.Run("empty signal list is an array", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		API{Signals: &apiSignalFixture{}}.ListSignals(w, apiResourceRequest(http.MethodGet, "", "", ""))
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `[]`, w.Body.String())
	})
	t.Run("group history omits private diagnostics", func(t *testing.T) {
		t.Parallel()

		f := &apiSignalFixture{events: []signal.Event{{
			SignalID:       "signal-id",
			Title:          "Backup",
			Kind:           signal.EventMissing,
			FailureMessage: "private diagnostic",
			At:             time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
		}}}
		w := httptest.NewRecorder()
		API{Signals: f}.History(w, apiResourceRequest(http.MethodGet, "", "", ""))
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `[{"signal_id":"signal-id","title":"Backup","kind":"missing","at":"2026-12-10T12:00:00Z"}]`, w.Body.String())
	})
	t.Run("unknown signal never reads its history", func(t *testing.T) {
		t.Parallel()

		f := &apiSignalFixture{err: signal.ErrUnknown}
		w := httptest.NewRecorder()
		API{Signals: f}.SignalHistory(w, apiResourceRequest(http.MethodGet, "", "id", "missing"))
		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Zero(t, f.historyCalls)
	})
	t.Run("known signal returns scoped history", func(t *testing.T) {
		t.Parallel()

		f := &apiSignalFixture{rows: []signal.Record{{ID: "signal-id"}}}
		w := httptest.NewRecorder()
		API{Signals: f}.SignalHistory(w, apiResourceRequest(http.MethodGet, "", "id", "signal-id"))
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `[]`, w.Body.String())
		assert.Equal(t, "signal-id", f.id)
		assert.Equal(t, 1, f.historyCalls)
	})
	t.Run("delete forwards target", func(t *testing.T) {
		t.Parallel()

		f := &apiSignalFixture{}
		w := httptest.NewRecorder()
		API{Signals: f, Logger: slog.Default()}.DeleteSignal(w, apiResourceRequest(http.MethodDelete, "", "id", "signal-id"))
		require.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, "signal-id", f.id)
	})
}

func TestSignalAPIExecutionLimits(t *testing.T) {
	t.Parallel()

	t.Run("configured durations round trip", func(t *testing.T) {
		t.Parallel()
		var input signalInput
		require.NoError(t, json.Unmarshal([]byte(`{"title":"Backup","every":"24h","max_runtime":"2h","runtime_warning":"30m","heartbeat_timeout":"2m","progress_timeout":"10m"}`), &input))
		record, err := input.saveRequest("")
		require.NoError(t, err)
		assert.Equal(t, 30*time.Minute, record.Limits.RuntimeWarning)
		assert.Equal(t, 2*time.Minute, record.Limits.HeartbeatTimeout)
		assert.Equal(t, 10*time.Minute, record.Limits.ProgressTimeout)
		view := signalView(signal.Record{Settings: record.Settings})
		assert.Equal(t, "30m0s", view.RuntimeWarning)
		assert.Equal(t, "2m0s", view.HeartbeatTimeout)
		assert.Equal(t, "10m0s", view.ProgressTimeout)
	})

	t.Run("invalid progress timeout returns its own field error", func(t *testing.T) {
		t.Parallel()
		_, err := (signalInput{Title: "Backup", Every: "24h", ProgressTimeout: "-1s"}).saveRequest("")
		var field *signal.FieldError
		require.ErrorAs(t, err, &field)
		assert.Equal(t, "progress_timeout", field.Field)
	})
}

func TestSuccessSummaries(t *testing.T) {
	t.Parallel()
	t.Run("enabled setting round trips", func(t *testing.T) {
		t.Parallel()
		var input signalInput
		require.NoError(t, json.Unmarshal([]byte(`{"title":"Backup","every":"24h","success_summaries":true}`), &input))
		record, err := input.saveRequest("")
		require.NoError(t, err)
		assert.True(t, record.SuccessSummaries)
		assert.False(t, record.FailureMessages)
		assert.True(t, signalView(signal.Record{Settings: record.Settings}).SuccessSummaries)
	})
	t.Run("disabled setting is omitted", func(t *testing.T) {
		t.Parallel()
		body, err := json.Marshal(signalView(signal.Record{}))
		require.NoError(t, err)
		assert.NotContains(t, string(body), "success_summaries")
	})
}

func TestSignalAPIDegradation(t *testing.T) {
	t.Parallel()
	t.Run("policy round trip and separate warning status", func(t *testing.T) {
		t.Parallel()
		var input signalInput
		require.NoError(t, json.Unmarshal([]byte(`{"title":"Backup","every":"24h","degradation_percent":50,"degradation_minimum":"10s","degradation_consecutive":3}`), &input))
		request, err := input.saveRequest("")
		require.NoError(t, err)
		assert.Equal(t, signal.DegradationPolicy{Percent: 50, Minimum: 10 * time.Second, Consecutive: 3}, request.Degradation)
		record := signal.Record{Settings: request.Settings,
			RuntimeDegraded: true,
			Status:          signal.Active}
		view := signalView(record)
		assert.Equal(t, 50, view.DegradationPercent)
		assert.Equal(t, "10s", view.DegradationMinimum)
		assert.Equal(t, 3, view.DegradationConsecutive)
		assert.True(t, view.RuntimeDegraded)
		assert.Equal(t, signal.Active, view.Status)
	})
	t.Run("invalid thresholds use their own field errors", func(t *testing.T) {
		t.Parallel()
		_, err := (signalInput{Title: "Backup", Every: "24h", DegradationPercent: -1}).saveRequest("")
		var field *signal.FieldError
		require.ErrorAs(t, err, &field)
		assert.Equal(t, "degradation_percent", field.Field)
	})
}
