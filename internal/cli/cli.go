// Package cli parses Echo deployment flags and environment variables.
package cli

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"net"
	"strconv"
	"time"

	appkitauth "github.com/containeroo/appkit/auth"
	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/role"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/urlpolicy"
)

const (
	// maxHistoryLimit defines the max history limit.
	maxHistoryLimit = 1_000_000
)

const (
	// defaultListenPort is the default application listener port.
	defaultListenPort = 8080
	// defaultManagementPort is the default operational listener port.
	defaultManagementPort = 8081
	// defaultIngestionPort accepts machine reports.
	defaultIngestionPort = 8082
	// defaultSessionLifetime sets the default browser session lifetime.
	defaultSessionLifetime = 30 * 24 * time.Hour
	// pingLimitDisabled disables optional per-process ping protection.
	pingLimitDisabled = 0
	// maxPingLimit bounds the configured ping rate and concurrency limits.
	maxPingLimit = 1_000_000
	// setupTokenMaskLimit limits the visible characters when masking setup tokens.
	setupTokenMaskLimit = 5
)

const (
	// sectionSetup groups first-administrator bootstrap settings.
	sectionSetup = "Initial setup"
	// sectionConfiguration groups declarative resource provisioning settings.
	sectionConfiguration = "Resource configuration"
	// sectionAppearance groups theme and icon catalog configuration.
	sectionAppearance = "Appearance"
	// sectionNotifications groups notification delivery settings.
	sectionNotifications = "Notifications"
	// sectionMaintenance groups database housekeeping settings.
	sectionMaintenance = "Maintenance"
)

// Flags holds Echo's deployment configuration.
type Flags struct {
	// Server contains the application and management listeners, route prefix and public URL.
	Server appkitconfig.Server
	// StatusListenAddress binds the opt-in public status listener.
	StatusListenAddress *net.TCPAddr
	// StatusPublicURL enables sharing controls and supplies the external status origin.
	StatusPublicURL string
	// StatusRateLimit bounds anonymous requests independently of ping traffic.
	StatusRateLimit int
	// IngestionListenAddress binds the dedicated reporting listener.
	IngestionListenAddress *net.TCPAddr
	// IngestionPublicURL supplies the external base for generated reporting URLs.
	IngestionPublicURL string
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
	// SchedulerBatchSize bounds distinct candidates processed in one scheduler transaction.
	SchedulerBatchSize int
	// DeliveryWorkers controls maximum concurrent notification sends.
	DeliveryWorkers int
	// Retry controls notification processing attempts.
	Retry signal.RetryPolicy
	// Metrics enables Prometheus exposition and instrumentation.
	Metrics bool
	// SystemDashboard enables administrator-only on-demand inspection.
	SystemDashboard bool
	// SystemTargets lists trusted management host:port addresses.
	SystemTargets []string
	// GroupQuotas limits resource creation independently in each group.
	GroupQuotas group.Quotas
	// ReportLimits bounds authenticated reports across ingestion replicas.
	ReportLimits ingestion.ReportLimits
	// PingConcurrency limits in-flight ping requests per process; zero disables it.
	PingConcurrency int
	// Ingestion controls optional durable ordinary-ping batching.
	Ingestion ingestion.Config
	// Roles selects the components started by this process.
	Roles role.Set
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

// Parse registers and parses Echo's deployment configuration.
func Parse(args []string, version string) (flags Flags, err error) {
	tf := appkitconfig.NewFlagSet("echo", "ECHO", version)
	tf.SectionOrder(
		appkitconfig.SectionServer,
		appkitconfig.SectionDatabase,
		sectionSetup,
		appkitconfig.SectionAuthentication,
		appkitconfig.SectionProxy,
		appkitconfig.SectionOIDC,
		sectionConfiguration,
		sectionAppearance,
		sectionNotifications,
		sectionMaintenance,
		appkitconfig.SectionLogging,
	)
	tf.NoPositional()

	finalizeServer := registerServerFlags(tf, &flags)
	registerRoleFlags(tf, &flags.Roles)
	registerIngestionFlags(tf, &flags.Ingestion)
	registerSchedulerFlags(tf, &flags.SchedulerBatchSize)
	appkitconfig.RegisterPostgres(tf, &flags.Database, appkitconfig.PostgresOptions{})
	registerSetupFlags(tf, &flags)
	finalizeAuthentication := registerAuthenticationFlags(tf, &flags)
	registerConfigurationFlags(tf, &flags)
	registerAppearanceFlags(tf, &flags)
	registerNotificationFlags(tf, &flags)
	registerQuotaFlags(tf, &flags.GroupQuotas)
	finalizeMaintenance := registerMaintenanceFlags(tf, &flags.Housekeeping)
	finalizeLogging := appkitconfig.RegisterLogging(tf, &flags.Logging)

	tf.Validate(flags.validateDeployment)

	if err := tf.Parse(args); err != nil {
		return Flags{}, err
	}

	finalizeServer()
	finalizeAuthentication()
	finalizeMaintenance()
	finalizeLogging()

	flags.Overrides = tf.Overrides()

	return flags, nil
}

// validateDeployment checks requirements shared across flag sections.
func (f *Flags) validateDeployment() error {
	if !f.Roles.Only(role.Status) && f.ReceiverEncryptionKey == "" {
		return errors.New("--receiver-encryption-key is required")
	}

	if f.SystemDashboard && !f.Metrics {
		return errors.New("system dashboard requires metrics")
	}

	return nil
}

// registerServerFlags binds listener settings and management instrumentation.
func registerServerFlags(tf *tinyflags.FlagSet, flags *Flags) func() {
	localhost := net.IPv4(127, 0, 0, 1)
	finalize := appkitconfig.RegisterServer(tf, &flags.Server, appkitconfig.ServerOptions{
		ListenAddress:           &net.TCPAddr{IP: localhost, Port: defaultListenPort},
		ManagementListenAddress: &net.TCPAddr{IP: localhost, Port: defaultManagementPort},
		PublicURL:               "http://" + net.JoinHostPort(localhost.String(), strconv.Itoa(defaultListenPort)),
	})

	tf.TCPAddrVar(&flags.IngestionListenAddress, "ingestion-listen-address", &net.TCPAddr{IP: localhost, Port: defaultIngestionPort}, "Address on which signal reports are accepted").
		Section(appkitconfig.SectionServer)
	tf.StringVar(&flags.IngestionPublicURL, "ingestion-public-url", "", "External base URL for signal reports (defaults to --public-url)").
		Section(appkitconfig.SectionServer).
		Placeholder("URL").
		Validate(tinyflags.MinLength(1)).
		Finalize(func(value string) string {
			return cmp.Or(value, flags.Server.PublicURL)
		}).
		FinalizeDefaultValue()

	tf.Validate(func() error {
		if _, err := urlpolicy.ParseBase(flags.IngestionPublicURL); err != nil {
			return fmt.Errorf("invalid ingestion public URL: %w", err)
		}
		return nil
	})

	tf.BoolVar(&flags.Metrics, "metrics", false, "Expose Prometheus metrics on the management listener").
		Section(appkitconfig.SectionServer)
	tf.BoolVar(&flags.SystemDashboard, "system-dashboard", false, "Enable the on-demand system dashboard").
		Section(appkitconfig.SectionServer)
	tf.StringSliceVar(&flags.SystemTargets, "system-targets", nil, "Management host:port targets for DNS discovery").
		Section(appkitconfig.SectionServer).
		Delimiter(",").
		TrimSpace()
	registerStatusFlags(tf, flags, localhost)
	tf.IntVar(&flags.ReportLimits.Signal, "signal-rate-limit", 0, "Reports per second per signal across replicas (0 disables)").
		Section(appkitconfig.SectionServer).
		Validate(tinyflags.Between(0, maxPingLimit)).
		Placeholder("N")
	tf.IntVar(&flags.ReportLimits.Group, "group-rate-limit", 0, "Reports per second per group across replicas (0 disables)").
		Section(appkitconfig.SectionServer).
		Validate(tinyflags.Between(0, maxPingLimit)).
		Placeholder("N")

	tf.IntVar(&flags.PingConcurrency, "ping-concurrency", pingLimitDisabled, "Maximum in-flight ping requests per instance (0 disables the limit)").
		Section(appkitconfig.SectionServer).
		Validate(tinyflags.Between(pingLimitDisabled, maxPingLimit)).
		Placeholder("N")

	return finalize
}

// registerSetupFlags binds the initial administrator setup credentials.
func registerSetupFlags(tf *tinyflags.FlagSet, flags *Flags) {
	tf.StringVar(&flags.SetupToken, "setup-token", "", "Initial administrator setup token (at least 32 bytes until setup is complete; generate with openssl rand -hex 32)").
		Section(sectionSetup).
		OverriddenValueMaskFn(tinyflags.MaskFirstLastLimit(setupTokenMaskLimit))
}

// registerAuthenticationFlags binds browser authentication and external identity provider settings.
func registerAuthenticationFlags(tf *tinyflags.FlagSet, flags *Flags) func() {
	finalize := appkitconfig.RegisterAuthMode(tf, &flags.Authentication.Mode, appkitauth.ModeLocal)
	appkitconfig.RegisterUserRegistration(tf, &flags.Authentication.AllowUserRegistration)
	appkitconfig.RegisterLocalLogin(tf, &flags.Authentication.LocalLogin)
	appkitconfig.RegisterSessionLifetime(tf, &flags.Authentication.SessionLifetime, defaultSessionLifetime)

	tf.StringSliceVar(&flags.AllowedGroups, "allowed-groups", nil, "Identity-provider groups allowed to sign in; empty permits any verified identity").
		Section(appkitconfig.SectionAuthentication)

	appkitconfig.RegisterProxy(tf, &flags.Proxy)
	appkitconfig.RegisterOIDC(tf, &flags.OIDC)

	return func() {
		finalize()

		// An explicitly empty group flag is parsed as a single empty string.
		if len(flags.AllowedGroups) == 1 && flags.AllowedGroups[0] == "" {
			flags.AllowedGroups = nil
		}
	}
}

// registerConfigurationFlags binds declarative resource provisioning settings.
func registerConfigurationFlags(tf *tinyflags.FlagSet, flags *Flags) {
	tf.StringVar(&flags.ConfigDirectory, "config-directory", "", "Directory containing declarative resource YAML (empty disables provisioning)").
		Section(sectionConfiguration).
		Placeholder("PATH")
}

// registerAppearanceFlags binds custom theme and receiver icon directories.
func registerAppearanceFlags(tf *tinyflags.FlagSet, flags *Flags) {
	tf.StringVar(&flags.ThemeDirectory, "theme-directory", "", "Directory containing custom theme YAML files").
		Section(sectionAppearance).
		Placeholder("PATH")

	tf.StringVar(&flags.IconDirectory, "icon-directory", "", "Directory containing additional receiver SVG icons").
		Section(sectionAppearance).
		Placeholder("PATH")
}

// registerNotificationFlags binds receiver encryption, templates, delivery workers and retry settings.
func registerNotificationFlags(tf *tinyflags.FlagSet, flags *Flags) {
	defaults := signal.DefaultRetryPolicy()

	tf.StringVar(&flags.ReceiverEncryptionKey, "receiver-encryption-key", "",
		"Receiver encryption key (exactly 32 literal bytes, not Base64-decoded; generate with openssl rand -base64 24)").
		Section(sectionNotifications).
		Validate(tinyflags.ExactLength(security.ReceiverEncryptionKeyBytes)).
		OverriddenValueMaskFn(tinyflags.MaskFirstLast)

	tf.StringSliceVar(&flags.TemplateDirectories, "template-directories", nil, "Additional notification template directories").
		Section(sectionNotifications).
		Placeholder("PATH")

	tf.IntVar(&flags.DeliveryWorkers, "delivery-workers", signal.DefaultDeliveryWorkers, "Concurrent notification delivery workers").
		Section(sectionNotifications).
		Placeholder("N").
		Validate(tinyflags.Between(1, signal.MaxDeliveryWorkers))

	tf.IntVar(&flags.Retry.MaxAttempts, "delivery-max-attempts", defaults.MaxAttempts, "Maximum attempts per notification retry budget").
		Section(sectionNotifications).
		Placeholder("N").
		Validate(tinyflags.Between(1, signal.MaxDeliveryAttempts))

	tf.DurationVar(&flags.Retry.InitialDelay, "retry-initial-delay", defaults.InitialDelay, "Initial notification retry delay").
		Section(sectionNotifications).
		Placeholder("DUR").
		Validate(tinyflags.Between(signal.MinRetryDelay, signal.MaxRetryDelay))

	tf.DurationVar(&flags.Retry.MaxDelay, "retry-max-delay", defaults.MaxDelay, "Maximum notification retry delay").
		Section(sectionNotifications).
		Placeholder("DUR").
		Validate(tinyflags.Between(signal.MinRetryDelay, signal.MaxRetryDelay))

	tf.Validate(flags.validateRetryPolicy)
}

// registerMaintenanceFlags binds retention and scheduling options to the housekeeping policy.
func registerMaintenanceFlags(tf *tinyflags.FlagSet, policy *maintenance.Policy) func() {
	defaults := maintenance.DefaultPolicy()

	tf.DurationVar(&policy.AvailabilityRetention, "availability-retention", defaults.AvailabilityRetention, "Availability reporting window").
		Section(sectionMaintenance).
		Placeholder("DUR").
		Validate(tinyflags.Between(maintenance.MinRetention, maintenance.MaxRetention))

	tf.IntVar(&policy.PingHistoryLimit, "ping-history-limit", defaults.PingHistoryLimit, "Maximum ordinary pings per signal and separate limit for detailed ping events (0 disables the count limit)").
		Section(sectionMaintenance).
		Placeholder("N").
		Validate(tinyflags.Between(0, maintenance.MaxHistoryLimit))

	tf.IntVar(&policy.PingHistoryRevision, "ping-history-revision", 0, "Increase when changing the ping history limit across replicas").
		Section(sectionMaintenance).
		Placeholder("N").
		Validate(tinyflags.Between(0, math.MaxInt32))

	tf.IntVar(&policy.EventHistoryLimit, "event-history-limit", defaults.EventHistoryLimit, "Maximum retained non-ping events per signal (0 disables the count limit)").
		Section(sectionMaintenance).
		Placeholder("N").
		Validate(tinyflags.Between(0, maintenance.MaxHistoryLimit))

	tf.IntVar(&policy.RunHistoryLimit, "run-history-limit", defaults.RunHistoryLimit, "Maximum retained completed executions per signal (0 disables the count limit)").
		Section(sectionMaintenance).
		Placeholder("N").
		Validate(tinyflags.Between(0, maintenance.MaxHistoryLimit))

	tf.IntVar(&policy.NotificationHistoryLimit, "notification-history-limit", defaults.NotificationHistoryLimit, "Maximum retained terminal notifications per signal (0 disables the count limit)").
		Section(sectionMaintenance).
		Placeholder("N").
		Validate(tinyflags.Between(0, maintenance.MaxHistoryLimit))

	tf.IntVar(&policy.PauseHistoryLimit, "pause-history-limit", defaults.PauseHistoryLimit, "Maximum retained closed pauses per signal (0 disables the count limit)").
		Section(sectionMaintenance).
		Placeholder("N").
		Validate(tinyflags.Between(0, maintenance.MaxHistoryLimit))

	tf.IntVar(&policy.MetricHistoryLimit, "metric-history-limit", defaults.MetricHistoryLimit, "Maximum samples per metric").
		Section(sectionMaintenance).Placeholder("N").
		Validate(tinyflags.Between(1, maintenance.MaxHistoryLimit))

	var unlimited bool
	tf.BoolVar(&unlimited, "allow-unlimited-history", false, "Allow zero history limits to retain records indefinitely").Section(sectionMaintenance)
	tf.Validate(func() error {
		if !unlimited && min(policy.PingHistoryLimit, policy.EventHistoryLimit, policy.RunHistoryLimit, policy.NotificationHistoryLimit, policy.PauseHistoryLimit) == 0 {
			return errors.New("zero history limits require --allow-unlimited-history")
		}
		return nil
	})

	return func() {
		policy.PingHistoryExplicit = pingHistoryExplicit(tf)
	}
}

// pingHistoryExplicit detects supplied settings even when they match their defaults.
func pingHistoryExplicit(tf *tinyflags.FlagSet) bool {
	return tf.Origin("ping-history-limit").Source != tinyflags.ValueSourceDefault ||
		tf.Origin("ping-history-revision").Source != tinyflags.ValueSourceDefault
}

// validateRetryPolicy ensures the retry backoff range is consistent.
func (f *Flags) validateRetryPolicy() error {
	if f.Retry.MaxDelay < f.Retry.InitialDelay {
		return errors.New("retry-max-delay must be at least retry-initial-delay")
	}

	return nil
}

// registerQuotaFlags binds optional deployment-wide ceilings applied separately to each group.
func registerQuotaFlags(tf *tinyflags.FlagSet, quotas *group.Quotas) {
	tf.IntVar(&quotas.Signals, "max-signals-per-group", 0, "Maximum signals per group (0 disables)").
		Section(sectionConfiguration).
		Validate(tinyflags.Between(0, maxHistoryLimit)).
		Placeholder("N")
	tf.IntVar(&quotas.Receivers, "max-receivers-per-group", 0, "Maximum receivers per group (0 disables)").
		Section(sectionConfiguration).
		Validate(tinyflags.Between(0, maxHistoryLimit)).
		Placeholder("N")
	tf.IntVar(&quotas.Secrets, "max-secrets-per-group", 0, "Maximum secrets per group (0 disables)").
		Section(sectionConfiguration).
		Validate(tinyflags.Between(0, maxHistoryLimit)).
		Placeholder("N")
}
