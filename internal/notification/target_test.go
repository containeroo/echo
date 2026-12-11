package notification

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/containeroo/notifykit/targets/email"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
)

func TestValidate(t *testing.T) {
	t.Parallel()

	t.Run("valid webhook", func(t *testing.T) {
		t.Parallel()

		cfg := signal.ReceiverSettings{
			URL:   "https://example.org/events",
			Title: `{{ .SignalID | upper }} {{ .Since | formatDuration }}`,
		}
		require.NoError(t, Validate(signal.Receiver{Kind: "webhook", Settings: cfg}))
	})

	t.Run("missing webhook URL", func(t *testing.T) {
		t.Parallel()

		require.Error(t, Validate(signal.Receiver{Kind: "webhook"}))
	})

	t.Run("valid email", func(t *testing.T) {
		t.Parallel()

		cfg := signal.ReceiverSettings{
			Host: "smtp.example.org",
			From: "alerts@example.org",
			To:   []string{"ops@example.org"},
			Port: 587,
		}
		require.NoError(t, Validate(signal.Receiver{Kind: "email", Settings: cfg}))
	})
}

func TestWebhookPresets(t *testing.T) {
	t.Parallel()

	t.Run("default", func(t *testing.T) {
		t.Parallel()

		checkPreset(t, "default")
	})

	t.Run("slack bot", func(t *testing.T) {
		t.Parallel()

		checkPreset(t, "slack-bot")
	})

	t.Run("slack webhook", func(t *testing.T) {
		t.Parallel()

		checkPreset(t, "slack-webhook")
	})

	t.Run("discord", func(t *testing.T) {
		t.Parallel()

		checkPreset(t, "discord")
	})

	t.Run("teams", func(t *testing.T) {
		t.Parallel()

		checkPreset(t, "microsoft-teams")
	})

	t.Run("ntfy", func(t *testing.T) {
		t.Parallel()

		checkPreset(t, "ntfy")
	})

	t.Run("gotify", func(t *testing.T) {
		t.Parallel()

		checkPreset(t, "gotify")
	})
}

// checkPreset checks the named webhook preset against the notification validator.
func checkPreset(t *testing.T, name string) {
	t.Helper()

	catalog, err := presets.Load(nil)
	require.NoError(t, err)
	for _, preset := range catalog["webhook"] {
		if preset.ID == name {
			validationErr := Validate(signal.Receiver{
				Kind: "webhook",
				Settings: signal.ReceiverSettings{
					URL:   "https://example.org/events",
					Title: preset.Title,
					Body:  preset.Body,
					Vars:  preset.Values(),
				},
			})
			require.NoError(t, validationErr)
			return
		}
	}

	require.FailNow(t, "preset missing", name)
}

func TestEventVocabulary(t *testing.T) {
	t.Parallel()

	t.Run("EventVocabulary", func(t *testing.T) {
		t.Parallel()

		data := message(signal.Event{SignalID: "backup", Kind: "restored"}).Data("", nil, "").(messageData)

		assert.Equal(t, "backup", data.SignalID)
		assert.Equal(t, "restored", data.Status)
		assert.Equal(t, "restored", data.Kind)
		assert.Equal(t, "Signal restored", data.EventLabel)

	})
}

func TestWebhookMethod(t *testing.T) {
	t.Parallel()

	t.Run("default POST", func(t *testing.T) {
		t.Parallel()

		checkWebhookMethod(t, "")
	})

	t.Run("POST", func(t *testing.T) {
		t.Parallel()

		checkWebhookMethod(t, "POST")
	})

	t.Run("GET", func(t *testing.T) {
		t.Parallel()

		checkWebhookMethod(t, "GET")
	})

	t.Run("PUT", func(t *testing.T) {
		t.Parallel()

		checkWebhookMethod(t, "PUT")
	})

	t.Run("PATCH", func(t *testing.T) {
		t.Parallel()

		checkWebhookMethod(t, "PATCH")
	})

	t.Run("DELETE", func(t *testing.T) {
		t.Parallel()

		checkWebhookMethod(t, "DELETE")
	})

	t.Run("TRACE", func(t *testing.T) {
		t.Parallel()

		checkWebhookMethod(t, "TRACE")
	})
}

// checkWebhookMethod verifies the method used for an outgoing notification.
func checkWebhookMethod(t *testing.T, method string) {
	t.Helper()

	received := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Method
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	receiver := signal.Receiver{
		ID:   "ops",
		Kind: "webhook",
		Settings: signal.ReceiverSettings{
			URL:    server.URL,
			Method: method,
		},
	}
	if method == "TRACE" {
		require.Error(t, Validate(receiver))
		return
	}

	sendErr := NewSender("dev").Send(
		t.Context(),
		receiver,
		signal.Event{
			SignalID: "backup",
			Kind:     "missing",
		},
	)
	require.NoError(t, sendErr)

	expected := method
	if expected == "" {
		expected = http.MethodPost
	}
	select {
	case actual := <-received:
		require.Equal(t, expected, actual)
	default:
		require.FailNow(t, "webhook request not received")
	}
}

func TestUnsignedWebhook(t *testing.T) {
	t.Parallel()

	t.Run("omits signature headers and retains idempotency", func(t *testing.T) {
		t.Parallel()

		headers := make(chan http.Header, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			headers <- r.Header.Clone()
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		receiver := signal.Receiver{
			ID:   "ops",
			Kind: "webhook",
			Settings: signal.ReceiverSettings{
				URL: server.URL,
			},
		}
		sendErr := NewSender("dev").Send(
			t.Context(),
			receiver,
			signal.Event{
				SignalID:   "backup",
				Kind:       "missing",
				DeliveryID: "delivery-1",
			},
		)
		require.NoError(t, sendErr)
		select {
		case received := <-headers:
			assert.Empty(t, received.Get("X-Echo-Timestamp"))
			assert.Empty(t, received.Get("X-Echo-Signature"))
			assert.Equal(t, "delivery-1", received.Get("Idempotency-Key"))
			assert.Equal(t, "echo/dev", received.Get("User-Agent"))
		default:
			require.FailNow(t, "webhook request not received")
		}
	})

	t.Run("rejects invalid nonempty keys", func(t *testing.T) {
		t.Parallel()

		receiver := signal.Receiver{
			Kind: "webhook",
			Settings: signal.ReceiverSettings{
				SigningKey: "short",
			},
		}
		sendErr := NewSender("dev").Send(t.Context(), receiver, signal.Event{})
		require.ErrorContains(t, sendErr, "signing key is invalid")
	})
}

func TestSignedWebhook(t *testing.T) {
	t.Parallel()

	t.Run("SignedWebhook", func(t *testing.T) {
		t.Parallel()

		key := "test-key-0123456789abcdef0123456789abcdef"
		signatures := make(chan bool, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			timestamp := r.Header.Get("X-Echo-Timestamp")
			mac := hmac.New(sha256.New, []byte(key))
			_, _ = mac.Write([]byte(timestamp + "\n" + r.Method + "\n" + r.URL.RequestURI() + "\n"))
			_, _ = mac.Write(body)
			signature := "sha256=" + hex.EncodeToString(mac.Sum(nil))
			signatures <- err == nil && timestamp != "" && hmac.Equal(
				[]byte(signature),
				[]byte(r.Header.Get("X-Echo-Signature")),
			) && strings.Contains(
				string(body),
				"backup",
			) && r.Method == "PATCH" && r.URL.RawQuery == "channel=ops"
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		receiver := signal.Receiver{
			ID:   "ops",
			Kind: "webhook",
			Settings: signal.ReceiverSettings{
				URL:        server.URL + "/hook?channel=ops",
				Method:     "PATCH",
				SigningKey: key,
			},
		}
		sendErr := NewSender("dev").Send(
			t.Context(),
			receiver,
			signal.Event{
				SignalID: "backup",
				Kind:     "missing",
			},
		)
		require.NoError(t, sendErr)
		require.True(t, <-signatures)

	})
}

func TestSendTest(t *testing.T) {
	t.Parallel()

	t.Run("uses saved method headers body and signature", func(t *testing.T) {
		t.Parallel()

		type received struct {
			method         string
			body           string
			headers        http.Header
			validSignature bool
		}
		messages := make(chan received, 2)
		key := "test-signing-key-0123456789abcdef"
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			stamp := r.Header.Get("X-Echo-Timestamp")
			mac := hmac.New(sha256.New, []byte(key))
			_, _ = mac.Write([]byte(stamp + "\n" + r.Method + "\n" + r.URL.RequestURI() + "\n"))
			_, _ = mac.Write(body)
			messages <- received{
				r.Method,
				string(body),
				r.Header.Clone(),
				stamp != "" && hmac.Equal(
					[]byte("sha256="+hex.EncodeToString(mac.Sum(nil))),
					[]byte(r.Header.Get("X-Echo-Signature")),
				),
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		receiver := signal.Receiver{
			ID:          "ops",
			Name:        "Operations",
			Kind:        "webhook",
			SkipMissing: true,
			Settings: signal.ReceiverSettings{
				URL:        server.URL + "/hook",
				Method:     http.MethodPatch,
				SigningKey: key,
				Headers:    map[string]string{"Authorization": "Bearer sample", "x-echo-test": "false"},
				Title:      "Custom subject",
				Body:       `{{ .SignalTitle }} | {{ .Title }} | {{ .Status }} | {{ .EventLabel }} | {{ .Test }}`,
			},
		}
		sender := NewSender("v0.1.0")
		require.NoError(t, sender.SendTest(t.Context(), receiver, "missing"))
		require.NoError(t, sender.SendTest(t.Context(), receiver, "restored"))
		require.Len(t, messages, 2)

		first, second := <-messages, <-messages

		assert.Equal(t, http.MethodPatch, first.method)
		assert.Equal(t, "Operations | [TEST] Custom subject | missing | Missing | true", first.body)
		assert.Equal(t, "Bearer sample", first.headers.Get("Authorization"))
		assert.Equal(t, "echo/v0.1.0", first.headers.Get("User-Agent"))
		assert.Equal(t, "echo/v0.1.0", second.headers.Get("User-Agent"))
		assert.Equal(t, []string{"true"}, first.headers.Values("X-Echo-Test"))
		assert.True(t, first.validSignature)
		assert.True(t, second.validSignature)
		assert.Contains(t, second.body, "restored | Signal restored | true")
		assert.True(t, strings.HasPrefix(first.headers.Get("Idempotency-Key"), "test-"))

		value := first.headers.Get("Idempotency-Key")
		assert.NotEqual(t, value, second.headers.Get("Idempotency-Key"))
		assert.Equal(t, "false", receiver.Settings.Headers["x-echo-test"])
		assert.Equal(t, "Custom subject", receiver.Settings.Title)
	})

	t.Run("uses the default subject without duplicating the prefix", func(t *testing.T) {
		t.Parallel()

		bodies := make(chan string, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			bodies <- string(body)
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		receiver := signal.Receiver{
			ID:   "ops",
			Name: "Operations",
			Kind: "webhook",
			Settings: signal.ReceiverSettings{
				URL:  server.URL,
				Body: `{{ .Title }}`,
			},
		}
		require.NoError(t, NewSender("dev").SendTest(t.Context(), receiver, "missing"))
		require.Len(t, bodies, 1)
		assert.Equal(t, "[TEST] Infrastructure / Operations: Missing", strings.TrimSpace(<-bodies))
	})

	t.Run("reports a rejected destination", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		defer server.Close()
		sendTestErr := NewSender("dev").SendTest(
			t.Context(),
			signal.Receiver{
				ID:   "ops",
				Name: "Operations",
				Kind: "webhook",
				Settings: signal.ReceiverSettings{
					URL: server.URL,
				},
			},
			"missing",
		)
		require.Error(t, sendTestErr)
	})
}

func TestSendTestLogging(t *testing.T) {
	t.Parallel()

	t.Run("successful delivery records status and duration", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		defer server.Close()
		var logs bytes.Buffer
		sender := NewSender("dev")
		sender.SetLogger(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
		receiver := signal.Receiver{
			ID:       "ops",
			Name:     "Slack",
			Kind:     "webhook",
			Settings: signal.ReceiverSettings{URL: server.URL},
		}

		require.NoError(t, sender.SendTest(t.Context(), receiver, "restored"))
		assert.Contains(t, logs.String(), `"event":"receiver_test_started"`)
		assert.Contains(t, logs.String(), `"event":"receiver_test_succeeded"`)
		assert.Contains(t, logs.String(), `"level":"DEBUG"`)
		assert.Contains(t, logs.String(), `"status_code":204`)
		assert.Contains(t, logs.String(), `"duration":`)
		assert.Contains(t, logs.String(), `"notification_event":"restored"`)
		assert.NotContains(t, logs.String(), server.URL)
	})

	t.Run("rejected delivery logs only sanitized diagnostics", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"ok":false,"error":"channel_not_found","private":"private_response_body"}`)
		}))
		defer server.Close()
		var logs bytes.Buffer
		sender := NewSender("dev")
		sender.SetLogger(slog.New(slog.NewJSONHandler(&logs, nil)))
		receiver := signal.Receiver{
			ID:   "ops",
			Name: "Slack",
			Kind: "webhook",
			Settings: signal.ReceiverSettings{
				URL:     server.URL + "/private_path",
				Headers: map[string]string{"Authorization": "Bearer private_token"},
				Response: signal.ResponseRule{JSON: &signal.ResponseJSON{
					Pointer:      "/ok",
					Equals:       json.RawMessage(`true`),
					ErrorPointer: "/error",
				}},
			},
		}

		require.ErrorIs(t, sender.SendTest(t.Context(), receiver, "missing"), signal.ErrTestDelivery)
		assert.Contains(t, logs.String(), `"level":"WARN"`)
		assert.Contains(t, logs.String(), `"event":"receiver_test_failed"`)
		assert.Contains(t, logs.String(), `"reason":"response_validation_failed"`)
		assert.Contains(t, logs.String(), `"error_code":"channel_not_found"`)
		assert.Contains(t, logs.String(), `"status_code":200`)
		assert.Contains(t, logs.String(), `"receiver_id":"ops"`)
		assert.NotContains(t, logs.String(), "receiver_test_started")
		assert.NotContains(t, logs.String(), "private_token")
		assert.NotContains(t, logs.String(), "private_response_body")
		assert.NotContains(t, logs.String(), server.URL)
	})
}

func TestTestEmail(t *testing.T) {
	t.Parallel()

	t.Run("renders the default test email", func(t *testing.T) {
		t.Parallel()

		receiver := signal.Receiver{Name: "Mail", Kind: "email"}
		event := testNotification(receiver, "delivery", time.Now(), "restored")
		configured, err := target(receiver, "echo/v0.1.0")
		require.NoError(t, err)

		mail, ok := configured.(*email.Target)
		require.True(t, ok)
		assert.Equal(t, "echo/v0.1.0", mail.Headers["X-Mailer"])

		rendered, err := mail.Render(payload(receiver, event))
		require.NoError(t, err)

		actual2 := strings.TrimSpace(rendered.Subject)
		assert.Equal(t, "[TEST] Infrastructure / Mail: Signal restored", actual2)
		assert.Contains(t, rendered.Body, "[TEST] Infrastructure / Mail")
		assert.Contains(t, rendered.Body, "Signal restored")
	})

	t.Run("prefixes a custom subject without changing the saved template", func(t *testing.T) {
		t.Parallel()

		saved := signal.Receiver{
			Name: "Mail",
			Kind: "email",
			Settings: signal.ReceiverSettings{
				Title: "Custom subject",
				Body:  "{{ .Title }}",
			},
		}
		receiver := saved
		event := testNotification(receiver, "delivery", time.Now(), "restored")
		configured, err := target(receiver, "echo/v0.1.0")
		require.NoError(t, err)

		mail, ok := configured.(*email.Target)
		require.True(t, ok)
		assert.Equal(t, "echo/v0.1.0", mail.Headers["X-Mailer"])

		rendered, err := mail.Render(payload(receiver, event))
		require.NoError(t, err)
		assert.Equal(t, "[TEST] Custom subject", rendered.Subject)
		assert.Equal(t, "[TEST] Custom subject", rendered.Body)
		assert.Equal(t, "Custom subject", saved.Settings.Title)
	})
}

func TestPreview(t *testing.T) {
	t.Parallel()

	t.Run("render title before body with variables and test flag", func(t *testing.T) {
		t.Parallel()

		title, body, err := Preview(
			"webhook",
			signal.ReceiverSettings{
				Title: `{{ .SignalTitle }}: {{ .Vars.status_label_restored }}`,
				Body:  `{"text":{{ .Title | json }}, "channel":{{ .Vars.channel | json }}, "test":{{ .Test | json }}}`,
				Vars:  map[string]string{"status_label_restored": "Recovered", "channel": "C123"},
			},
			"restored",
			true,
		)
		require.NoError(t, err)
		assert.Equal(t, "[TEST] Nightly backup: Recovered", title)

		expectedJSON := `{"text":"[TEST] Nightly backup: Recovered", "channel":"C123", "test":true}`
		assert.JSONEq(t, expectedJSON, body)
	})

	t.Run("signal metadata is available in both templates", func(t *testing.T) {
		t.Parallel()

		title, body, err := Preview(
			"webhook",
			signal.ReceiverSettings{
				Title: `{{ .Labels.environment }} / {{ .SignalTitle }}`,
				Body:  `{"title":{{ .Title | json }},"description":{{ .Description | json }},"service":{{ .Labels.service | json }},"fallback":{{ .Labels.unknown | default "none" | json }}}`,
			},
			"missing",
			false,
		)
		require.NoError(t, err)
		assert.Equal(t, "production / Nightly backup", title)

		expectedJSON := `{"title":"production / Nightly backup","description":"Daily database backup to object storage.","service":"postgresql","fallback":"none"}`
		assert.JSONEq(t, expectedJSON, body)
	})

	t.Run("missing variables use template defaults", func(t *testing.T) {
		t.Parallel()

		title, _, err := Preview("email", signal.ReceiverSettings{}, "missing", false)
		require.NoError(t, err)
		assert.Equal(t, "Infrastructure / Nightly backup: Missing", title)
	})

	t.Run("rejects invalid event", func(t *testing.T) {
		t.Parallel()

		_, _, err := Preview("email", signal.ReceiverSettings{}, "test", true)
		require.ErrorIs(t, err, signal.ErrInvalid)
	})
}

func TestResponseValidation(t *testing.T) {
	t.Parallel()

	t.Run("accepts JSON true and rejects false despite HTTP 200", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Header.Get("X-Echo-Test") == "true" {
				_, _ = io.WriteString(w, `{"ok":false,"error":"private-token"}`)
				return
			}
			_, _ = io.WriteString(w, `{"ok":true}`)
		}))
		defer server.Close()
		receiver := signal.Receiver{
			Kind: "webhook",
			Settings: signal.ReceiverSettings{
				URL: server.URL,
				Headers: map[string]string{
					"Authorization": "Bearer private-token",
				},
				Response: signal.ResponseRule{
					JSON: &signal.ResponseJSON{
						Pointer:      "/ok",
						Equals:       json.RawMessage(`true`),
						ErrorPointer: "/error",
					},
				},
			},
		}
		sendErr := NewSender("dev").Send(
			t.Context(),
			receiver,
			signal.Event{
				Kind:     "restored",
				SignalID: "backup",
			},
		)
		require.NoError(t, sendErr)

		err := NewSender("dev").SendTest(t.Context(), receiver, "restored")
		var failure *signal.TestDeliveryError

		require.ErrorAs(t, err, &failure)
		assert.Equal(t, http.StatusOK, failure.StatusCode)
		assert.NotContains(t, err.Error(), "private-token")
		assert.True(t, failure.ResponseRejected)
		assert.Empty(t, failure.ErrorCode)
	})

	t.Run("validates all template branches", func(t *testing.T) {
		t.Parallel()

		receiver := signal.Receiver{
			Kind: "webhook",
			Settings: signal.ReceiverSettings{
				URL:  "https://example.org",
				Body: `{{ if eq .Status "restored" }}{{ .Nonexistent }}{{ end }}`,
			},
		}
		require.Error(t, Validate(receiver))
	})
}

func TestTestDeliveryError(t *testing.T) {
	t.Parallel()

	settings := signal.ReceiverSettings{
		URL: "https://example.org/hook?token=private%5Ftoken",
		Headers: map[string]string{
			"Authorization": "Bearer other_token",
		},
		Response: signal.ResponseRule{
			JSON: &signal.ResponseJSON{
				Pointer:      "/ok",
				Equals:       json.RawMessage(`true`),
				ErrorPointer: "/error",
			},
		},
	}

	t.Run("extracts a configured JSON error code from NotifyKit", func(t *testing.T) {
		t.Parallel()

		err := settings.Response.Rule().Evaluate(
			http.StatusOK,
			[]byte(`{"ok":false,"error":"channel_not_found"}`),
		)
		require.Error(t, err)

		failure := testDeliveryError(settings, http.StatusOK, err)

		assert.True(t, failure.ResponseRejected)
		assert.Equal(t, "channel_not_found", failure.ErrorCode)
		assert.NotContains(t, failure.Error(), "channel_not_found")
	})

	t.Run("suppresses echoed authorization", func(t *testing.T) {
		t.Parallel()

		err := settings.Response.Rule().Evaluate(http.StatusOK, []byte(`{"ok":false,"error":"other_token"}`))
		require.Error(t, err)
		assert.Empty(t, testDeliveryError(settings, http.StatusOK, err).ErrorCode)
	})

	t.Run("suppresses echoed template variable credentials", func(t *testing.T) {
		t.Parallel()
		cfg := settings
		cfg.Vars = map[string]string{"token": "Bearer private_variable_token"}
		err := cfg.Response.Rule().Evaluate(http.StatusOK, []byte(`{"ok":false,"error":"private_variable_token"}`))
		require.Error(t, err)
		assert.Empty(t, testDeliveryError(cfg, http.StatusOK, err).ErrorCode)
	})

	t.Run("suppresses encoded URL credentials", func(t *testing.T) {
		t.Parallel()

		err := settings.Response.Rule().Evaluate(
			http.StatusOK,
			[]byte(`{"ok":false,"error":"private_token"}`),
		)
		require.Error(t, err)
		assert.Empty(t, testDeliveryError(settings, http.StatusOK, err).ErrorCode)
	})

	t.Run("suppresses arbitrary response text", func(t *testing.T) {
		t.Parallel()

		err := settings.Response.Rule().Evaluate(
			http.StatusOK,
			[]byte(`{"ok":false,"error":"private message with credentials"}`),
		)
		require.Error(t, err)
		assert.Empty(t, testDeliveryError(settings, http.StatusOK, err).ErrorCode)
	})

	t.Run("suppresses text matcher diagnostics", func(t *testing.T) {
		t.Parallel()

		expected := "ok"
		cfg := signal.ReceiverSettings{
			Response: signal.ResponseRule{
				Text: &signal.ResponseText{
					Equals: &expected,
				},
			},
		}
		err := cfg.Response.Rule().Evaluate(http.StatusOK, []byte("private_token"))
		require.Error(t, err)

		failure := testDeliveryError(cfg, http.StatusOK, err)

		assert.True(t, failure.ResponseRejected)
		assert.Empty(t, failure.ErrorCode)
	})

	t.Run("reports actual rejected delivery", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"ok":false,"error":"channel_not_found"}`)
		}))
		defer server.Close()
		cfg := settings
		cfg.URL = server.URL
		receiver := signal.Receiver{Kind: "webhook", Settings: cfg}
		var failure *signal.TestDeliveryError
		sendTestErr := NewSender("dev").SendTest(t.Context(), receiver, "missing")
		require.ErrorAs(t, sendTestErr, &failure)
		assert.True(t, failure.ResponseRejected)
		assert.Equal(t, "channel_not_found", failure.ErrorCode)

		err := NewSender("dev").Send(
			t.Context(),
			receiver,
			signal.Event{
				SignalID: "backup",
				Kind:     "missing",
			},
		)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "channel_not_found")
	})
}

func TestSenderUserAgent(t *testing.T) {
	t.Parallel()

	t.Run("uses the release version for normal delivery", func(t *testing.T) {
		t.Parallel()

		received := make(chan string, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			received <- r.UserAgent()
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		receiver := signal.Receiver{Kind: "webhook", Settings: signal.ReceiverSettings{URL: server.URL}}
		sendErr := NewSender("v0.1.0").Send(
			t.Context(),
			receiver,
			signal.Event{
				SignalID: "backup",
				Kind:     "missing",
			},
		)
		require.NoError(t, sendErr)
		require.Len(t, received, 1)
		assert.Equal(t, "echo/v0.1.0", <-received)
		assert.Nil(t, receiver.Settings.Headers)
	})

	t.Run("overrides reserved headers in normal and test delivery", func(t *testing.T) {
		t.Parallel()

		received := make(chan http.Header, 2)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			received <- r.Header.Clone()
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		receiver := signal.Receiver{
			Kind: "webhook",
			Settings: signal.ReceiverSettings{
				URL: server.URL,
				Headers: map[string]string{
					"uSeR-aGeNt":       "custom/1.0",
					"User-Agent":       "other",
					"X-Custom":         "value",
					"idempotency-key":  "fake",
					"x-echo-test":      "true",
					"x-echo-signature": "fake",
					"x-echo-timestamp": "fake",
				},
			},
		}
		sender := NewSender("v0.1.0")
		sendErr := sender.Send(
			t.Context(),
			receiver,
			signal.Event{
				SignalID:   "backup",
				Kind:       "missing",
				DeliveryID: "delivery-1",
			},
		)
		require.NoError(t, sendErr)
		require.NoError(t, sender.SendTest(t.Context(), receiver, "restored"))
		require.Len(t, received, 2)

		normal, test := <-received, <-received

		assert.Equal(t, []string{"echo/v0.1.0"}, normal.Values("User-Agent"))
		assert.Equal(t, []string{"echo/v0.1.0"}, test.Values("User-Agent"))
		assert.Equal(t, "value", normal.Get("X-Custom"))
		assert.Equal(t, "value", test.Get("X-Custom"))
		assert.Equal(t, "delivery-1", normal.Get("Idempotency-Key"))
		assert.Equal(t, "true", test.Get("X-Echo-Test"))
		assert.Empty(t, normal.Get("X-Echo-Test"))
		assert.Empty(t, normal.Get("X-Echo-Signature"))
		assert.Empty(t, test.Get("X-Echo-Signature"))
		assert.Empty(t, normal.Get("X-Echo-Timestamp"))
		assert.Empty(t, test.Get("X-Echo-Timestamp"))
		assert.Equal(t, []string{"delivery-1"}, normal.Values("Idempotency-Key"))
		assert.True(t, strings.HasPrefix(test.Get("Idempotency-Key"), "test-"))

		expected2 := map[string]string{
			"uSeR-aGeNt":       "custom/1.0",
			"User-Agent":       "other",
			"X-Custom":         "value",
			"idempotency-key":  "fake",
			"x-echo-test":      "true",
			"x-echo-signature": "fake",
			"x-echo-timestamp": "fake",
		}
		assert.Equal(t, expected2, receiver.Settings.Headers)
	})

	t.Run("defaults an empty build version to dev", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "echo/dev", NewSender("").userAgent)
	})
}

func TestReservedWebhookHeader(t *testing.T) {
	t.Parallel()

	t.Run("user agent", func(t *testing.T) {
		t.Parallel()

		assertReservedHeader(t, "user-agent")
	})

	t.Run("idempotency", func(t *testing.T) {
		t.Parallel()

		assertReservedHeader(t, "IDEMPOTENCY-KEY")
	})

	t.Run("test marker", func(t *testing.T) {
		t.Parallel()

		assertReservedHeader(t, "x-echo-test")
	})

	t.Run("timestamp", func(t *testing.T) {
		t.Parallel()

		assertReservedHeader(t, "x-echo-timestamp")
	})

	t.Run("signature", func(t *testing.T) {
		t.Parallel()

		assertReservedHeader(t, "X-ECHO-SIGNATURE")
	})

	t.Run("custom header", func(t *testing.T) {
		t.Parallel()

		validationErr := Validate(signal.Receiver{
			Kind: "webhook",
			Settings: signal.ReceiverSettings{
				URL: "https://example.org/events",
				Headers: map[string]string{
					"Authorization": "Bearer sample",
					"Content-Type":  "application/json",
				},
			},
		})
		require.NoError(t, validationErr)
	})

	t.Run("legacy values are removed even when no delivery identifier exists", func(t *testing.T) {
		t.Parallel()

		headers := webhookHeaders(
			map[string]string{
				"idempotency-key": "fake",
				"x-echo-test":     "true",
				"User-Agent":      "fake",
			},
			signal.Event{},
		)
		assert.Empty(t, headers)
	})
}

// assertReservedHeader verifies that reserved webhook headers fail validation.
func assertReservedHeader(t *testing.T, name string) {
	t.Helper()

	err := Validate(signal.Receiver{
		Kind: "webhook",
		Settings: signal.ReceiverSettings{
			URL: "https://example.org/events",
			Headers: map[string]string{
				name: "fake",
			},
		},
	})
	require.ErrorContains(t, err, "managed by Echo")
}

func TestSignalNotificationURL(t *testing.T) {
	t.Parallel()

	t.Run("respects route prefix", func(t *testing.T) {
		t.Parallel()

		sender := NewSender("dev")
		sender.SetPublicURL("https://echo.example.org/", "/echo")
		event := signal.Event{GroupID: "group", SignalID: "backup"}

		assert.Equal(t, "https://echo.example.org/echo/groups/group/signals/backup", sender.signalURL(event))

		sender.SetPublicURL("https://echo.example.org/echo/", "/echo")

		assert.Equal(t, "https://echo.example.org/echo/groups/group/signals/backup", sender.signalURL(event))
	})

	t.Run("omits unsafe or malformed public URLs", func(t *testing.T) {
		t.Parallel()

		sender := NewSender("dev")
		event := signal.Event{GroupID: "group", SignalID: "backup"}
		sender.SetPublicURL("https://user:password@echo.example.org", "")

		assert.Empty(t, sender.signalURL(event))

		sender.SetPublicURL("javascript:alert(1)", "")

		assert.Empty(t, sender.signalURL(event))

		sender.SetPublicURL("https://echo.example.org?query=1", "")

		assert.Empty(t, sender.signalURL(event))
	})

	t.Run("omits nonexistent signal links for tests", func(t *testing.T) {
		t.Parallel()

		sender := NewSender("dev")
		sender.SetPublicURL("https://echo.example.org", "")
		actual2 := sender.signalURL(signal.Event{
			Test:     true,
			GroupID:  "g",
			SignalID: "s",
		})
		assert.Empty(t, actual2)
		assert.Empty(t, sender.signalURL(signal.Event{SignalID: "s"}))
		assert.Empty(t, testNotification(
			signal.Receiver{},
			"id",
			time.Now(),
			signal.EventMissing,
		).SignalURL)
	})
}

func TestFailureMessageTemplate(t *testing.T) {
	t.Parallel()

	body, err := bodyTemplate(signal.ReceiverWebhook, `{"message":{{ .FailureMessage | json }},"reason":{{ .Reason | json }}}`)
	require.NoError(t, err)
	data := payload(signal.Receiver{}, signal.Event{
		Kind:           signal.EventMissing,
		Reason:         "Explicit failure report",
		FailureMessage: "Disk \"full\"\nRetry later",
	})
	rendered, err := body.Render(data.Data("Backup"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"message":"Disk \"full\"\nRetry later","reason":"Explicit failure report"}`, string(rendered))
}

func TestRuntimeWarningPreview(t *testing.T) {
	t.Parallel()

	t.Run("default title and status distinguish a warning from an outage", func(t *testing.T) {
		t.Parallel()
		title, body, err := Preview("webhook", signal.ReceiverSettings{}, signal.EventRuntimeWarning, false)
		require.NoError(t, err)
		assert.Contains(t, title, "Slow execution")
		assert.Contains(t, body, `"runtime_warning"`)
	})
}

func TestExecutionSummaryTemplate(t *testing.T) {
	t.Parallel()
	body, err := bodyTemplate(signal.ReceiverWebhook, `{"summary":{{ .ExecutionSummary | json }},"failure":{{ .FailureMessage | json }}}`)
	require.NoError(t, err)
	data := payload(signal.Receiver{}, signal.Event{
		Kind:             signal.EventRestored,
		ExecutionSummary: "Backed up \"database\"\nChecksums verified",
	})
	rendered, err := body.Render(data.Data("Backup"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"summary":"Backed up \"database\"\nChecksums verified","failure":""}`, string(rendered))
}
