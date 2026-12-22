package cli

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/signal"
)

// testReceiverEncryptionKey is a valid, non-secret key used by flag tests.
const testReceiverEncryptionKey = "0123456789abcdef0123456789abcdef"

func TestTemplateDirectories(t *testing.T) {
	t.Parallel()

	t.Run("TemplateDirectories", func(t *testing.T) {
		t.Parallel()

		flags, err := Parse(
			[]string{
				"--receiver-encryption-key", testReceiverEncryptionKey,
				"--database-url",
				"postgres://localhost/echo",
				"--template-directories",
				"first",
				"--template-directories",
				"second",
			},
			"test",
		)
		require.NoError(t, err)
		require.Equal(t, []string{"first", "second"}, flags.TemplateDirectories)

	})
}

func TestMetricsFlag(t *testing.T) {
	t.Parallel()

	t.Run("disabled by default", func(t *testing.T) {
		t.Parallel()

		flags, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo"}, "test")
		require.NoError(t, err)
		require.False(t, flags.Metrics)
	})

	t.Run("enabled explicitly", func(t *testing.T) {
		t.Parallel()

		flags, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--metrics"}, "test")
		require.NoError(t, err)
		require.True(t, flags.Metrics)
	})
}

func TestExternalAuthenticationAndPoolFlags(t *testing.T) {
	t.Parallel()

	flags, err := Parse([]string{
		"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo",
		"--database-max-conns", "12",
		"--database-min-idle-conns", "2",
		"--auth-mode", "oidc",
		"--oidc-issuer", "https://idp.example.org",
		"--oidc-client-id", "echo",
		"--oidc-client-secret", "example-client-secret",
		"--oidc-session-secret", "example-session-secret-0123456789",
		"--trusted-proxy-cidrs", "127.0.0.1/32",
		"--trusted-username-headers", "X-Remote-User",
	}, "test")
	require.NoError(t, err)

	require.Equal(t, "oidc", string(flags.Authentication.Mode))
	require.Equal(t, "https://idp.example.org", flags.OIDC.Issuer)
	require.Equal(t, "echo", flags.OIDC.ClientID)
	require.Equal(t, "example-client-secret", flags.OIDC.ClientSecret.Reveal())
	require.Equal(t, "example-session-secret-0123456789", flags.OIDC.SessionSecret.Reveal())
	require.Equal(t, []string{"127.0.0.1/32"}, flags.Proxy.TrustedCIDRs)
	require.Equal(t, []string{"X-Remote-User"}, flags.Proxy.UsernameHeaders)
	require.Equal(t, int32(12), flags.Database.MaxConns)
	require.Equal(t, int32(2), flags.Database.MinIdleConns)
}

func TestDeliveryWorkers(t *testing.T) {
	t.Parallel()

	t.Run("default", func(t *testing.T) {
		t.Parallel()
		flags, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo"}, "test")
		require.NoError(t, err)
		require.Equal(t, 4, flags.DeliveryWorkers)
	})
	t.Run("configured", func(t *testing.T) {
		t.Parallel()
		flags, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--delivery-workers", "8"}, "test")
		require.NoError(t, err)
		require.Equal(t, 8, flags.DeliveryWorkers)
	})
	t.Run("zero rejected", func(t *testing.T) {
		t.Parallel()
		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--delivery-workers", "0"}, "test")
		require.ErrorContains(t, err, "delivery-workers")
	})
	t.Run("excessive count rejected", func(t *testing.T) {
		t.Parallel()
		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--delivery-workers", "33"}, "test")
		require.ErrorContains(t, err, "delivery-workers")
	})
}

func TestPolicyFlags(t *testing.T) {
	t.Parallel()

	t.Run("independent per-signal history limits", func(t *testing.T) {
		t.Parallel()
		flags, err := Parse([]string{
			"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo",
			"--ping-history-revision", "3", "--event-history-limit", "0", "--run-history-limit", "7",
			"--notification-history-limit", "23", "--pause-history-limit", "4",
		}, "test")
		require.NoError(t, err)
		require.Equal(t, 3, flags.Housekeeping.PingHistoryRevision)
		require.Zero(t, flags.Housekeeping.EventHistoryLimit)
		require.Equal(t, 7, flags.Housekeeping.RunHistoryLimit)
		require.Equal(t, 23, flags.Housekeeping.NotificationHistoryLimit)
		require.Equal(t, 4, flags.Housekeeping.PauseHistoryLimit)
		require.Equal(t, maintenance.DefaultPingHistoryLimit, flags.Housekeeping.PingHistoryLimit)
	})

	t.Run("ping history limit rejects negative values", func(t *testing.T) {
		t.Parallel()
		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--ping-history-limit", "-1"}, "test")
		require.ErrorContains(t, err, "ping-history-limit")
	})

	t.Run("defaults", func(t *testing.T) {
		t.Parallel()

		flags, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo"}, "test")
		require.NoError(t, err)
		require.Equal(t, maintenance.DefaultPolicy(), flags.Housekeeping)
		require.Equal(t, signal.DefaultRetryPolicy(), flags.Retry)
	})

	t.Run("inclusive lower bounds", func(t *testing.T) {
		t.Parallel()

		flags, err := Parse([]string{
			"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo",
			"--history-retention", "1h",
			"--notification-retention", "1h",
			"--maintenance-interval", "1m",
			"--delivery-workers", "1",
			"--delivery-max-attempts", "1",
			"--retry-max-delay", "1s",
			"--retry-initial-delay", "1s",
		}, "test")
		require.NoError(t, err)
		require.Equal(t, maintenance.Policy{
			HistoryRetention:         time.Hour,
			PingHistoryLimit:         maintenance.DefaultPingHistoryLimit,
			EventHistoryLimit:        maintenance.DefaultEventHistoryLimit,
			RunHistoryLimit:          maintenance.DefaultRunHistoryLimit,
			NotificationHistoryLimit: maintenance.DefaultNotificationHistoryLimit,
			PauseHistoryLimit:        maintenance.DefaultPauseHistoryLimit,
			NotificationRetention:    time.Hour,
			Interval:                 time.Minute,
		}, flags.Housekeeping)
		require.Equal(t, 1, flags.DeliveryWorkers)
		require.Equal(t, signal.RetryPolicy{
			MaxAttempts:  1,
			InitialDelay: time.Second,
			MaxDelay:     time.Second,
		}, flags.Retry)
	})

	t.Run("inclusive upper bounds", func(t *testing.T) {
		t.Parallel()

		flags, err := Parse([]string{
			"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo",
			"--history-retention", "8760h",
			"--notification-retention", "8760h",
			"--maintenance-interval", "8760h",
			"--delivery-workers", "32",
			"--delivery-max-attempts", "100",
			"--retry-initial-delay", "24h",
			"--retry-max-delay", "24h",
		}, "test")
		require.NoError(t, err)
		require.Equal(t, maintenance.Policy{
			HistoryRetention:         8760 * time.Hour,
			PingHistoryLimit:         maintenance.DefaultPingHistoryLimit,
			EventHistoryLimit:        maintenance.DefaultEventHistoryLimit,
			RunHistoryLimit:          maintenance.DefaultRunHistoryLimit,
			NotificationHistoryLimit: maintenance.DefaultNotificationHistoryLimit,
			PauseHistoryLimit:        maintenance.DefaultPauseHistoryLimit,
			NotificationRetention:    8760 * time.Hour,
			Interval:                 8760 * time.Hour,
		}, flags.Housekeeping)
		require.Equal(t, 32, flags.DeliveryWorkers)
		require.Equal(t, signal.RetryPolicy{
			MaxAttempts:  100,
			InitialDelay: 24 * time.Hour,
			MaxDelay:     24 * time.Hour,
		}, flags.Retry)
	})

	t.Run("history-retention below minimum", func(t *testing.T) {
		t.Parallel()

		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--history-retention", "59m"}, "test")
		require.ErrorContains(t, err, "history-retention")
	})

	t.Run("history-retention above maximum", func(t *testing.T) {
		t.Parallel()

		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--history-retention", "8760h1ns"}, "test")
		require.ErrorContains(t, err, "history-retention")
	})

	t.Run("notification-retention below minimum", func(t *testing.T) {
		t.Parallel()

		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--notification-retention", "59m"}, "test")
		require.ErrorContains(t, err, "notification-retention")
	})

	t.Run("notification-retention above maximum", func(t *testing.T) {
		t.Parallel()

		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--notification-retention", "8760h1ns"}, "test")
		require.ErrorContains(t, err, "notification-retention")
	})

	t.Run("maintenance-interval below minimum", func(t *testing.T) {
		t.Parallel()

		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--maintenance-interval", "59s"}, "test")
		require.ErrorContains(t, err, "maintenance-interval")
	})

	t.Run("maintenance-interval above maximum", func(t *testing.T) {
		t.Parallel()

		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--maintenance-interval", "8760h1ns"}, "test")
		require.ErrorContains(t, err, "maintenance-interval")
	})

	t.Run("delivery-max-attempts below minimum", func(t *testing.T) {
		t.Parallel()

		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--delivery-max-attempts", "0"}, "test")
		require.ErrorContains(t, err, "delivery-max-attempts")
	})

	t.Run("delivery-max-attempts above maximum", func(t *testing.T) {
		t.Parallel()

		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--delivery-max-attempts", "101"}, "test")
		require.ErrorContains(t, err, "delivery-max-attempts")
	})

	t.Run("retry-initial-delay below minimum", func(t *testing.T) {
		t.Parallel()

		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--retry-initial-delay", "999ms"}, "test")
		require.ErrorContains(t, err, "retry-initial-delay")
	})

	t.Run("retry-initial-delay above maximum", func(t *testing.T) {
		t.Parallel()

		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--retry-initial-delay", "24h1ns"}, "test")
		require.ErrorContains(t, err, "retry-initial-delay")
	})

	t.Run("retry-max-delay below minimum", func(t *testing.T) {
		t.Parallel()

		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--retry-max-delay", "999ms"}, "test")
		require.ErrorContains(t, err, "retry-max-delay")
	})

	t.Run("retry-max-delay above maximum", func(t *testing.T) {
		t.Parallel()

		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo", "--retry-max-delay", "24h1ns"}, "test")
		require.ErrorContains(t, err, "retry-max-delay")
	})

	t.Run("retry maximum below initial delay", func(t *testing.T) {
		t.Parallel()

		_, err := Parse([]string{
			"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo",
			"--retry-max-delay", "5s",
			"--retry-initial-delay", "10s",
		}, "test")
		require.ErrorContains(t, err, "retry-max-delay must be at least retry-initial-delay")
	})
}

func TestSecretEnvironment(t *testing.T) {
	t.Setenv("ECHO__SECRET_WEBHOOK_TOKEN", "test-credential")
	t.Setenv("WEBHOOK_TOKEN", "test-credential")

	_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo"}, "test")
	require.NoError(t, err)
}

func TestPolicyEnvironment(t *testing.T) {
	t.Run("environment values bind directly", func(t *testing.T) {
		t.Setenv("ECHO__HISTORY_RETENTION", "48h")
		t.Setenv("ECHO__PING_HISTORY_LIMIT", "0")
		t.Setenv("ECHO__NOTIFICATION_RETENTION", "72h")
		t.Setenv("ECHO__MAINTENANCE_INTERVAL", "2h")
		t.Setenv("ECHO__DELIVERY_WORKERS", "6")
		t.Setenv("ECHO__DELIVERY_MAX_ATTEMPTS", "7")
		t.Setenv("ECHO__RETRY_INITIAL_DELAY", "15s")
		t.Setenv("ECHO__RETRY_MAX_DELAY", "30s")
		t.Setenv("ECHO__METRICS", "true")

		flags, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo"}, "test")
		require.NoError(t, err)
		require.Equal(t, maintenance.Policy{
			HistoryRetention:         48 * time.Hour,
			EventHistoryLimit:        maintenance.DefaultEventHistoryLimit,
			RunHistoryLimit:          maintenance.DefaultRunHistoryLimit,
			NotificationHistoryLimit: maintenance.DefaultNotificationHistoryLimit,
			PauseHistoryLimit:        maintenance.DefaultPauseHistoryLimit,
			NotificationRetention:    72 * time.Hour,
			Interval:                 2 * time.Hour,
		}, flags.Housekeeping)
		require.Equal(t, 6, flags.DeliveryWorkers)
		require.Equal(t, signal.RetryPolicy{
			MaxAttempts:  7,
			InitialDelay: 15 * time.Second,
			MaxDelay:     30 * time.Second,
		}, flags.Retry)
		require.True(t, flags.Metrics)
	})

	t.Run("environment range validation", func(t *testing.T) {
		t.Setenv("ECHO__MAINTENANCE_INTERVAL", "1s")

		_, err := Parse([]string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo"}, "test")
		require.Error(t, err)
	})

	t.Run("cross-flag validation includes environment values", func(t *testing.T) {
		t.Setenv("ECHO__RETRY_INITIAL_DELAY", "2m")

		_, err := Parse([]string{
			"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo",
			"--retry-max-delay", "1m",
		}, "test")
		require.ErrorContains(t, err, "retry-max-delay must be at least retry-initial-delay")
	})
}

func TestReceiverEncryptionKey(t *testing.T) {
	// Clear any inherited deployment key so missing-value checks are deterministic.
	t.Setenv("ECHO__RECEIVER_ENCRYPTION_KEY", "")
	require.NoError(t, os.Unsetenv("ECHO__RECEIVER_ENCRYPTION_KEY"))

	t.Run("missing", func(t *testing.T) {
		_, err := Parse([]string{"--database-url", "postgres://localhost/echo"}, "test")
		require.ErrorContains(t, err, "receiver-encryption-key")
	})

	t.Run("empty", func(t *testing.T) {
		_, err := Parse([]string{"--database-url", "postgres://localhost/echo", "--receiver-encryption-key="}, "test")
		require.ErrorContains(t, err, "receiver-encryption-key")
	})

	t.Run("too short", func(t *testing.T) {
		_, err := Parse([]string{"--database-url", "postgres://localhost/echo", "--receiver-encryption-key", strings.Repeat("a", 31)}, "test")
		require.ErrorContains(t, err, "must be exactly 32 bytes")
	})

	t.Run("too long", func(t *testing.T) {
		_, err := Parse([]string{"--database-url", "postgres://localhost/echo", "--receiver-encryption-key", strings.Repeat("a", 33)}, "test")
		require.ErrorContains(t, err, "must be exactly 32 bytes")
	})

	t.Run("literal bytes", func(t *testing.T) {
		flags, err := Parse([]string{"--database-url", "postgres://localhost/echo", "--receiver-encryption-key", testReceiverEncryptionKey}, "test")
		require.NoError(t, err)
		require.Equal(t, testReceiverEncryptionKey, flags.ReceiverEncryptionKey)
	})

	t.Run("multibyte characters", func(t *testing.T) {
		key := strings.Repeat("é", 16)
		flags, err := Parse([]string{"--database-url", "postgres://localhost/echo", "--receiver-encryption-key", key}, "test")
		require.NoError(t, err)
		require.Equal(t, key, flags.ReceiverEncryptionKey)
	})

	t.Run("environment", func(t *testing.T) {
		t.Setenv("ECHO__RECEIVER_ENCRYPTION_KEY", testReceiverEncryptionKey)
		flags, err := Parse([]string{"--database-url", "postgres://localhost/echo"}, "test")
		require.NoError(t, err)
		require.Equal(t, testReceiverEncryptionKey, flags.ReceiverEncryptionKey)
	})

	t.Run("invalid environment", func(t *testing.T) {
		t.Setenv("ECHO__RECEIVER_ENCRYPTION_KEY", "too-short")
		_, err := Parse([]string{"--database-url", "postgres://localhost/echo"}, "test")
		require.ErrorContains(t, err, "must be exactly 32 bytes")
	})
}

func TestResourceLimits(t *testing.T) {
	t.Parallel()
	flags, err := Parse([]string{
		"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo",
		"--signal-rate-limit=2", "--group-rate-limit=25", "--max-signals-per-group=50",
		"--max-receivers-per-group=10", "--max-secrets-per-group=5",
	}, "test")
	require.NoError(t, err)
	require.Equal(t, 2, flags.ReportLimits.Signal)
	require.Equal(t, 25, flags.ReportLimits.Group)
	require.Equal(t, 50, flags.GroupQuotas.Signals)
	require.Equal(t, 10, flags.GroupQuotas.Receivers)
	require.Equal(t, 5, flags.GroupQuotas.Secrets)
}
