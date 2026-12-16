package signal

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/pkg/ascii"
)

const (
	// maxResourceIDLength bounds signal and receiver identifiers.
	maxResourceIDLength = 128
	// maxSignalTitleLength bounds signal titles in bytes.
	maxSignalTitleLength = 256
	// maxPingAliasLength bounds readable ping aliases.
	maxPingAliasLength = 32
	// maxReceiverNameLength bounds receiver names in bytes.
	maxReceiverNameLength = 128
	// maxReceiverDescriptionLength bounds receiver descriptions in bytes.
	maxReceiverDescriptionLength = 512
	// receiverTestTimeout bounds a manual receiver test.
	receiverTestTimeout = 15 * time.Second
)

// SignalQueries reads authorized signal definitions and recent events.
type SignalQueries interface {
	Signals(context.Context) ([]Record, error)
	Signal(context.Context, string) (Record, error)
	// SignalByPath resolves a scoped browser slug.
	SignalByPath(context.Context, string) (Record, error)
	Events(context.Context) ([]Event, error)
	EventsForSignal(context.Context, string) ([]Event, error)
}

// ReceiverQueries reads non-sensitive receiver metadata.
type ReceiverQueries interface {
	Receivers(context.Context) ([]ReceiverMetadata, error)
	ReceiverMetadata(context.Context, string) (ReceiverMetadata, error)
}

// SignalMutations manages signal definitions and receiver assignments.
type SignalMutations interface {
	SaveSignal(context.Context, Record) (string, error)
	SetSignalReceiverEnabled(context.Context, string, string, bool) error
	DeleteSignal(context.Context, string) error
	MoveSignal(context.Context, string, string, string, string, []string) error
}

// ReceiverMutations manages receiver definitions without exposing their settings.
type ReceiverMutations interface {
	SaveReceiver(context.Context, Receiver) (string, error)
	DeleteReceiver(context.Context, string) error
}

// Reporter records successful and failed signal reports.
type Reporter interface {
	Ping(context.Context, string, string) error
	Fail(context.Context, string, string) error
}

// Operations combines the application capabilities required by HTTP routing.
type Operations interface {
	SignalQueries
	ReceiverQueries
	SignalMutations
	ReceiverMutations
	Reporter
	ExecutionReporter
	ExecutionQueries
	PauseControls
	// ResetRuntimeBaseline starts a new learning period for an authorized signal.
	ResetRuntimeBaseline(context.Context, string) error
	HistoryRepository
	// Receiver loads editable settings in the receiver's authorized owning scope.
	Receiver(context.Context, string) (Receiver, error)
	// ReceiverByPath resolves editable settings by scoped browser slug.
	ReceiverByPath(context.Context, string) (Receiver, error)
}

// receiverTestLoader exposes resolved receiver settings only for manual delivery tests.
type receiverTestLoader interface {
	// ReceiverForTest loads authorized settings with credentials resolved.
	ReceiverForTest(context.Context, string) (Receiver, error)
}

// Repository adds the persistence-only operation used for a manual delivery test.
type Repository interface {
	Operations
	receiverTestLoader
}

// ReportMetrics records accepted signal reports without exposing signal identity.
type ReportMetrics interface {
	// RecordReport counts one committed execution or heartbeat report.
	RecordReport(kind ReportKind)
}

// noopReportMetrics provides a default observer for services constructed without instrumentation.
type noopReportMetrics struct{}

// RecordReport intentionally discards accepted report metrics.
func (noopReportMetrics) RecordReport(ReportKind) {}

// serviceOperations promotes only application operations, never persistence-only credential reads.
type serviceOperations interface {
	Operations
}

// Service validates signal definitions and delegates transactional changes to storage.
type Service struct {
	// serviceOperations delegates operations that need no additional service behavior.
	serviceOperations
	// testReceivers is deliberately not embedded so resolved credential reads cannot be promoted.
	testReceivers receiverTestLoader
	// icons validates receiver catalog selections.
	icons *icon.Catalog
	// metrics records successful reports when configured.
	metrics ReportMetrics
	// validateReceiver checks receiver settings with the configured delivery adapter.
	validateReceiver func(Receiver) error
}

// New configures signal validation and its persistence contract.
func New(repo Repository, validate func(Receiver) error, metrics ReportMetrics, catalog *icon.Catalog) *Service {
	if metrics == nil {
		metrics = noopReportMetrics{}
	}
	return &Service{
		serviceOperations: repo,
		testReceivers:     repo,
		icons:             catalog,
		validateReceiver:  validate,
		metrics:           metrics,
	}
}

// ResetRuntimeBaseline validates the signal identifier before resetting its detector.
func (s *Service) ResetRuntimeBaseline(ctx context.Context, id string) error {
	if err := validateID(id); err != nil {
		return err
	}
	return s.serviceOperations.ResetRuntimeBaseline(ctx, id)
}

// Ping records a successful report only after its persistence operation commits.
func (s *Service) Ping(ctx context.Context, address, token string) error {
	if err := s.serviceOperations.Ping(ctx, address, token); err != nil {
		return err
	}
	s.metrics.RecordReport(ReportPing)
	return nil
}

// Fail records an accepted explicit failure only after its persistence operation commits.
func (s *Service) Fail(ctx context.Context, address, token string) error {
	if err := s.serviceOperations.Fail(ctx, address, token); err != nil {
		return err
	}
	s.metrics.RecordReport(ReportFailure)
	return nil
}

// ErrInvalid marks rejected signal or receiver settings.
var ErrInvalid = errors.New("invalid settings")

// validateID rejects IDs containing unsupported characters or lengths.
func validateID(id string) error {
	if !validIDLength(id) || !validIDCharacters(id) {
		return InvalidField("id", fmt.Sprintf("Use 1–%d letters, digits, underscores or hyphens for the ID.", maxResourceIDLength))
	}
	return nil
}

// validIDLength enforces the signal and receiver ID size bounds.
func validIDLength(id string) bool { return len(id) > 0 && len(id) <= maxResourceIDLength }

// validIDCharacters accepts only ASCII letters, digits, underscores, and hyphens.
func validIDCharacters(id string) bool {
	return ascii.All(id, ascii.IsAlphanumeric[byte], "_-")
}

// ValidateSignal checks a submitted signal without persisting it.
func ValidateSignal(m Record) error {
	if err := validateOptionalID(m.ID); err != nil {
		return err
	}
	if err := validatePingAlias(m.PingAlias); err != nil {
		return err
	}
	if strings.TrimSpace(m.Title) == "" || len(m.Title) > maxSignalTitleLength {
		return InvalidField("title", fmt.Sprintf("Enter a title of 1–%d characters.", maxSignalTitleLength))
	}
	if err := validateMetadata(m); err != nil {
		return err
	}
	if err := m.ValidateExecutionLimits(); err != nil {
		return err
	}
	if err := m.Validate(); err != nil {
		return err
	}

	if err := ValidateReceiverAssignments(m); err != nil {
		return err
	}

	if !validPingTokenConfiguration(m) {
		return InvalidField("ping_token", "Invalid token configuration.")
	}

	return nil
}

// ValidateReceiverAssignments rejects disabled destinations that are not assigned.
func ValidateReceiverAssignments(m Record) error {
	for _, id := range m.DisabledReceivers {
		if !slices.Contains(m.Receivers, id) {
			return InvalidField("disabled_receiver_ids", "Muted receivers must be assigned to the signal.")
		}
	}
	return nil
}

// validatePingAlias accepts an empty alias or a short lowercase URL-safe name.
func validatePingAlias(alias string) error {
	if alias == "" {
		return nil
	}
	if !validPingAlias(alias) {
		return InvalidField("ping_alias", fmt.Sprintf("Use 1–%d lowercase letters, digits or hyphens, starting and ending with a letter or digit.", maxPingAliasLength))
	}
	return nil
}

// ValidateReceiverInput checks submitted settings without persisting them.
func (s *Service) ValidateReceiverInput(r Receiver) error {
	if err := validateReceiverMetadata(r); err != nil {
		return err
	}
	if err := ValidateReceiverPreferences(r, s.icons); err != nil {
		return err
	}
	if err := ValidatePresetVariables(r.Settings); err != nil {
		return err
	}
	if r.KeepSigningKey && !canKeepSigningKey(r) {
		return InvalidField("signing_key", "Cannot keep a signing key for this operation.")
	}
	sample, err := SampleReceiverSecrets(r)
	if err != nil {
		return err
	}
	if !sample.ValidSigningKey() {
		return InvalidField("signing_key", "Use a random key of 32–256 URL-safe characters.")
	}

	if err := s.validateReceiver(sample); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return nil
}

// validateReceiverMetadata checks the receiver identifier, name and description.
func validateReceiverMetadata(r Receiver) error {
	if err := validateOptionalID(r.ID); err != nil {
		return err
	}
	if strings.TrimSpace(r.Name) == "" || len(r.Name) > maxReceiverNameLength {
		return InvalidField("name", fmt.Sprintf("Enter a receiver name of 1–%d characters.", maxReceiverNameLength))
	}
	if len(r.Description) > maxReceiverDescriptionLength {
		return InvalidField("description", fmt.Sprintf("Use at most %d characters.", maxReceiverDescriptionLength))
	}
	return nil
}

// validateOptionalID accepts an empty ID for creation or validates a persisted identifier.
func validateOptionalID(id string) error {
	if id == "" {
		return nil
	}
	return validateID(id)
}

// SaveSignal validates and saves a signal, returning its generated identifier.
func (s *Service) SaveSignal(ctx context.Context, m Record) (string, error) {
	if err := ValidateSignal(m); err != nil {
		return "", err
	}
	return s.serviceOperations.SaveSignal(ctx, m)
}

// SaveReceiver validates and saves a receiver, returning its generated identifier.
func (s *Service) SaveReceiver(ctx context.Context, r Receiver) (string, error) {
	if err := s.ValidateReceiverInput(r); err != nil {
		return "", err
	}
	return s.serviceOperations.SaveReceiver(ctx, r)
}

// ErrTestDelivery reports a failed receiver test without exposing delivery credentials.
var ErrTestDelivery = errors.New("test notification failed")

// TestDeliveryError carries bounded diagnostics for an authorized receiver test.
type TestDeliveryError struct {
	// StatusCode is the returned HTTP status, or zero if unavailable.
	StatusCode int
	// ResponseRejected identifies rejection by the configured response rule.
	ResponseRejected bool
	// ErrorCode contains an optional sanitized identifier from an explicitly selected JSON error pointer.
	ErrorCode string
}

// Error returns a credential-free test failure message.
func (e *TestDeliveryError) Error() string { return ErrTestDelivery.Error() }

// Unwrap identifies a rejected test delivery.
func (e *TestDeliveryError) Unwrap() error { return ErrTestDelivery }

// TestReceiver delivers one synthetic notification without updating signals or the delivery queue.
func (s *Service) TestReceiver(ctx context.Context, id string, send func(context.Context, Receiver) error) error {
	if err := validateID(id); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, receiverTestTimeout)
	defer cancel()
	receiver, err := s.testReceivers.ReceiverForTest(ctx, id)
	if err != nil {
		return err
	}
	// The database snapshot is closed before making any external network request.
	err = send(ctx, receiver)
	if err == nil {
		return nil
	}

	if delivery, ok := errors.AsType[*TestDeliveryError](err); ok && delivery != nil {
		return &TestDeliveryError{
			StatusCode:       delivery.StatusCode,
			ResponseRejected: delivery.ResponseRejected,
			ErrorCode:        delivery.ErrorCode,
		}
	}

	return ErrTestDelivery
}

// validPingTokenConfiguration accepts an absent digest or a SHA-256 digest on a secured signal.
func validPingTokenConfiguration(m Record) bool {
	return len(m.PingTokenHash) == 0 || (m.Secure && len(m.PingTokenHash) == sha256.Size)
}

// validPingAlias checks the syntax and size of a nonempty custom ping alias.
func validPingAlias(alias string) bool {
	return len(alias) <= maxPingAliasLength &&
		ascii.All(alias, ascii.IsLowerAlphanumeric[byte], "-") &&
		!strings.HasPrefix(alias, "-") && !strings.HasSuffix(alias, "-")
}

// canKeepSigningKey permits retaining the key only when updating a webhook without a replacement.
func canKeepSigningKey(r Receiver) bool {
	return r.ID != "" && r.Kind == ReceiverWebhook && r.Settings.SigningKey == ""
}

// ValidSigningKey accepts optional signing keys on webhook receivers after secret resolution.
func (r Receiver) ValidSigningKey() bool {
	return r.Kind != ReceiverWebhook || r.Settings.SigningKey == "" || security.ValidSecret(r.Settings.SigningKey)
}
