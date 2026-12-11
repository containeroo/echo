// Package cli parses Echo deployment flags and environment variables.
package cli

import (
	"errors"
	"net"
	"strconv"
	"time"

	appkitauth "github.com/containeroo/appkit/auth"
	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
)

const (
	// defaultListenPort is the default application listener port.
	defaultListenPort = 8080
	// defaultManagementPort is the default operational listener port.
	defaultManagementPort = 8081
	// defaultSessionLifetime sets the default browser session lifetime.
	defaultSessionLifetime = 30 * 24 * time.Hour
	// setupTokenMaskLimit limits the visible characters when masking setup tokens.
	setupTokenMaskLimit = 5
)

const (
	// sectionSetup groups first-administrator bootstrap settings.
	sectionSetup = "Initial setup"
	// sectionAppearance groups theme catalog configuration.
	sectionAppearance = "Appearance"
	// sectionNotifications groups notification delivery settings.
	sectionNotifications = "Notifications"
	// sectionMaintenance groups database housekeeping settings.
	sectionMaintenance = "Maintenance"
)

// Flags holds the deployment configuration for both listeners and browser authentication.
type Flags struct {
	// Server contains the application and management listeners, route prefix and public URL.
	Server appkitconfig.Server
	// Authentication contains the selected mode and session lifetime.
	Authentication appkitconfig.Authentication
	// Proxy contains trusted peer and identity header settings.
	Proxy appkitconfig.Proxy
	// OIDC contains the identity provider and browser-flow settings.
	OIDC appkitconfig.OIDC
	// Logging contains diagnostic and access logging settings.
	Logging appkitconfig.Logging
	// Housekeeping controls persisted history retention.
	Housekeeping maintenance.Policy
	// DeliveryWorkers controls maximum concurrent notification sends.
	DeliveryWorkers int
	// Retry controls notification processing attempts.
	Retry signal.RetryPolicy
	// Metrics enables Prometheus exposition and instrumentation.
	Metrics bool
	// Database selects the PostgreSQL database.
	Database appkitconfig.Postgres
	// ThemeDirectory overlays embedded palettes with deployment-specific YAML files.
	ThemeDirectory string
	// IconDirectory contains additional receiver SVGs loaded during startup.
	IconDirectory string
	// ConfigDirectory contains deployment-managed monitoring resources.
	ConfigDirectory string
	// TemplateDirectories lists filesystem directories that override bundled notification templates.
	TemplateDirectories []string
	// ReceiverEncryptionKey protects stored receiver settings with authenticated encryption.
	ReceiverEncryptionKey string
	// SetupToken authorizes creation of the initial local administrator.
	SetupToken string
	// AllowedGroups restricts external login to any matching identity-provider group; empty disables the gate.
	AllowedGroups []string
	// Overrides describes values explicitly supplied by flags or environment variables.
	Overrides tinyflags.Overrides
}

// Parse registers Appkit's shared flags alongside Echo's own settings.
func Parse(args []string, version string) (flags Flags, err error) {
	tf := appkitconfig.NewFlagSet("echo", "ECHO", version)
	tf.SectionOrder(
		appkitconfig.SectionServer,
		appkitconfig.SectionDatabase,
		sectionSetup,
		appkitconfig.SectionAuthentication,
		appkitconfig.SectionProxy,
		appkitconfig.SectionOIDC,
		sectionAppearance,
		sectionNotifications,
		sectionMaintenance,
		appkitconfig.SectionLogging,
	)

	tf.NoPositional()

	localhost := net.IPv4(127, 0, 0, 1)
	finalizeServer := appkitconfig.RegisterServer(tf, &flags.Server, appkitconfig.ServerOptions{
		ListenAddress:           &net.TCPAddr{IP: localhost, Port: defaultListenPort},
		ManagementListenAddress: &net.TCPAddr{IP: localhost, Port: defaultManagementPort},
		PublicURL:               "http://" + net.JoinHostPort(localhost.String(), strconv.Itoa(defaultListenPort)),
	})

	finalizeAuthentication := appkitconfig.RegisterAuthMode(tf, &flags.Authentication.Mode, appkitauth.ModeLocal)
	appkitconfig.RegisterUserRegistration(tf, &flags.Authentication.AllowUserRegistration)
	appkitconfig.RegisterLocalLogin(tf, &flags.Authentication.LocalLogin)
	appkitconfig.RegisterSessionLifetime(tf, &flags.Authentication.SessionLifetime, defaultSessionLifetime)
	appkitconfig.RegisterProxy(tf, &flags.Proxy)
	appkitconfig.RegisterOIDC(tf, &flags.OIDC)
	finalizeLogging := appkitconfig.RegisterLogging(tf, &flags.Logging)

	tf.BoolVar(&flags.Metrics, "metrics", false, "Expose Prometheus metrics on the management listener").
		Section(appkitconfig.SectionLogging)

	appkitconfig.RegisterPostgres(tf, &flags.Database, appkitconfig.PostgresOptions{})

	tf.StringVar(&flags.SetupToken, "setup-token", "", "Initial administrator setup token (at least 32 bytes until setup is complete; generate with openssl rand -hex 32)").
		Section(sectionSetup).
		OverriddenValueMaskFn(tinyflags.MaskFirstLastLimit(setupTokenMaskLimit))

	tf.StringSliceVar(&flags.AllowedGroups, "allowed-groups", nil, "Identity-provider groups allowed to sign in; empty permits any verified identity").
		Section(appkitconfig.SectionAuthentication)

	tf.StringVar(&flags.ConfigDirectory, "config-directory", "", "Directory containing declarative resource YAML (empty disables provisioning)").
		Section(sectionSetup)

	tf.StringVar(&flags.ThemeDirectory, "theme-directory", "", "Directory containing custom theme YAML files").
		Section(sectionAppearance)

	tf.StringVar(&flags.IconDirectory, "icon-directory", "", "Directory containing additional receiver SVG icons").
		Section(sectionAppearance)

	tf.StringVar(&flags.ReceiverEncryptionKey, "receiver-encryption-key", "", "Receiver encryption key (exactly 32 literal bytes, not Base64-decoded; generate with openssl rand -base64 24)").
		Section(sectionNotifications).
		Required().
		Validate(tinyflags.ExactLength(security.ReceiverEncryptionKeyBytes)).
		OverriddenValueMaskFn(tinyflags.MaskFirstLast)

	tf.StringSliceVar(&flags.TemplateDirectories, "template-directories", nil, "Additional notification template directories").
		Section(sectionNotifications)

	registerMaintenanceFlags(tf, &flags.Housekeeping)
	registerDeliveryFlags(tf, &flags)

	if err := tf.Parse(args); err != nil {
		return Flags{}, err
	}

	finalizeServer()
	finalizeAuthentication()
	finalizeLogging()

	// An explicitly empty group flag is parsed as a single empty string.
	if len(flags.AllowedGroups) == 1 && flags.AllowedGroups[0] == "" {
		flags.AllowedGroups = nil
	}

	flags.Overrides = tf.Overrides()

	return flags, nil
}

// registerMaintenanceFlags binds retention and scheduling options to the housekeeping policy.
func registerMaintenanceFlags(tf *tinyflags.FlagSet, policy *maintenance.Policy) {
	defaults := maintenance.DefaultPolicy()
	tf.DurationVar(&policy.HistoryRetention, "history-retention", defaults.HistoryRetention, "Retention of signal events").
		Section(sectionMaintenance).
		Validate(tinyflags.Between(maintenance.MinRetention, maintenance.MaxRetention))

	tf.DurationVar(&policy.NotificationRetention, "notification-retention", defaults.NotificationRetention, "Retention of terminal notification records and attempts").
		Section(sectionMaintenance).
		Validate(tinyflags.Between(maintenance.MinRetention, maintenance.MaxRetention))

	tf.DurationVar(&policy.Interval, "maintenance-interval", defaults.Interval, "Interval between housekeeping runs").
		Section(sectionMaintenance).
		Validate(tinyflags.Between(maintenance.MinInterval, maintenance.MaxRetention))
}

// registerDeliveryFlags binds worker and retry options and validates the backoff range.
func registerDeliveryFlags(tf *tinyflags.FlagSet, flags *Flags) {
	defaults := signal.DefaultRetryPolicy()
	tf.IntVar(&flags.DeliveryWorkers, "delivery-workers", signal.DefaultDeliveryWorkers, "Concurrent notification delivery workers").
		Section(sectionNotifications).
		Validate(tinyflags.Between(1, signal.MaxDeliveryWorkers))

	tf.IntVar(&flags.Retry.MaxAttempts, "delivery-max-attempts", defaults.MaxAttempts, "Maximum attempts per notification retry budget").
		Section(sectionNotifications).
		Validate(tinyflags.Between(1, signal.MaxDeliveryAttempts))

	tf.DurationVar(&flags.Retry.InitialDelay, "retry-initial-delay", defaults.InitialDelay, "Initial notification retry delay").
		Section(sectionNotifications).
		Validate(tinyflags.Between(signal.MinRetryDelay, signal.MaxRetryDelay))

	tf.DurationVar(&flags.Retry.MaxDelay, "retry-max-delay", defaults.MaxDelay, "Maximum notification retry delay").
		Section(sectionNotifications).
		Validate(tinyflags.Between(signal.MinRetryDelay, signal.MaxRetryDelay))

	tf.Validate(func() error {
		if flags.Retry.MaxDelay < flags.Retry.InitialDelay {
			return errors.New("retry-max-delay must be at least retry-initial-delay")
		}
		return nil
	})
}
