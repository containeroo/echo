// Package configuration loads the desired monitoring resources from deployment YAML.
package configuration

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
)

// Configuration is a complete snapshot of desired resources.
type Configuration struct {
	// Groups contains group definitions.
	Groups []Group
	// Secrets contains global and group credential bindings.
	Secrets []Secret
	// Receivers contains global and group notification definitions.
	Receivers []Receiver
	// Signals contains group-owned monitoring definitions.
	Signals []Signal
}

// Identity identifies a resource independently of its display name and file path.
type Identity struct {
	// Name is the stable configuration key.
	Name string
	// Group identifies the owning group; empty denotes global scope for scoped resources.
	Group string
	// AdoptID explicitly selects an existing unmanaged resource by UUID.
	AdoptID string
	// Revision optionally protects this resource from stale configurations.
	Revision *int64
	// Origin identifies the source file and document for diagnostics.
	Origin string `json:"-"`
}

// Group defines an organizational scope.
type Group struct {
	Identity
	// Spec contains editable group configuration.
	Spec GroupSpec
}

// GroupSpec describes a group's display properties.
type GroupSpec struct {
	// Name is the group's display label.
	Name string
	// Icon selects a built-in group symbol.
	Icon string `json:",omitempty"`
	// IconColor sets the group symbol's RGB color.
	IconColor string `json:",omitempty"`
}

// Secret defines a named deployment credential binding.
type Secret struct {
	Identity
	// Adopt permits taking ownership of an existing secret with this scoped name.
	Adopt bool
	// Spec selects a deployment binding.
	Spec Binding
}

// Binding refers to an existing environment variable or mounted secret file.
type Binding struct {
	// Source selects env or file.
	Source secret.Source `yaml:"source"`
	// Binding identifies the external credential without containing its value.
	Binding string `yaml:"binding"`
}

// Input converts a deployment binding to Echo's existing secret model.
func (b Binding) Input(name string) (secret.Input, error) {
	if b.Source != secret.Environment && b.Source != secret.File {
		return secret.Input{}, errors.New("credential source must be env or file")
	}

	input := secret.Input{
		Name:   name,
		Source: b.Source,
		Value:  b.Binding,
	}

	return input, secret.Validate(input)
}

// Receiver defines a scoped notification destination.
type Receiver struct {
	Identity
	// Spec contains the desired receiver settings.
	Spec ReceiverSpec
}

// ReceiverSpec holds the complete desired notification configuration.
type ReceiverSpec struct {
	// Name is the receiver display label.
	Name string
	// Description documents the destination.
	Description string
	// Kind selects webhook or email.
	Kind signal.ReceiverKind
	// Icon selects a catalog icon.
	Icon string
	// SkipMissing disables missing and runtime warning notifications.
	SkipMissing bool
	// SkipRestored disables restored notifications.
	SkipRestored bool
	// Settings contains the complete delivery configuration.
	Settings signal.ReceiverSettings
}

// Record converts the desired receiver to the existing domain model.
func (r ReceiverSpec) Record() signal.Receiver {
	return signal.Receiver{
		Name:         r.Name,
		Description:  r.Description,
		Kind:         r.Kind,
		Icon:         r.Icon,
		SkipMissing:  r.SkipMissing,
		SkipRestored: r.SkipRestored,
		Settings:     r.Settings,
	}
}

// Signal defines a monitoring resource in one configured group.
type Signal struct {
	Identity
	// Spec contains the desired monitoring configuration.
	Spec SignalSpec
	// TokenDigest holds the resolved ping credential digest, never its plaintext.
	TokenDigest []byte
}

// SignalSpec contains configuration, not monitoring state.
type SignalSpec struct {
	// Metrics defines accepted observations and alert thresholds.
	Metrics []signal.Metric `yaml:"metrics" json:",omitempty"`
	// Title is the signal display label.
	Title string `yaml:"title"`
	// Description documents the workload.
	Description string `yaml:"description"`
	// PingAlias selects an optional permanent readable reporting alias.
	PingAlias string `yaml:"ping-alias"`
	// Labels holds classification metadata.
	Labels signal.Labels `yaml:"labels"`
	// Schedule sets the expected check-in cadence.
	Schedule Schedule `yaml:"schedule"`
	// Execution controls optional runtime monitoring.
	Execution Execution `yaml:"execution"`
	// Receivers references configuration keys in the group or global namespace.
	Receivers []string `yaml:"receivers"`
	// StartImmediately arms a newly created signal.
	StartImmediately bool `yaml:"start-immediately"`
	// PingToken enables authentication using a deployment binding.
	PingToken *Binding `yaml:"ping-token"`
}

// Schedule contains interval or cron scheduling configuration.
type Schedule struct {
	// Every is the interval between expected reports.
	Every string `yaml:"every"`
	// Cron selects a five-field cron expression instead of an interval.
	Cron string `yaml:"cron"`
	// Timezone is the cron timezone.
	Timezone string `yaml:"timezone"`
	// GracePeriod is the permitted delay after the expected check-in.
	GracePeriod string `yaml:"grace-period"`
}

// Execution configures optional per-run monitoring and diagnostic retention.
type Execution struct {
	// MaxRuntime is the hard execution deadline.
	MaxRuntime string `yaml:"max-runtime"`
	// RuntimeWarning is the non-failing warning threshold.
	RuntimeWarning string `yaml:"runtime-warning"`
	// HeartbeatTimeout limits the gap between liveness reports.
	HeartbeatTimeout string `yaml:"heartbeat-timeout"`
	// ProgressTimeout limits the gap between explicit progress reports.
	ProgressTimeout string `yaml:"progress-timeout"`
	// DegradationPercent enables runtime degradation detection when positive.
	DegradationPercent int `yaml:"degradation-percent" json:",omitempty"`
	// DegradationMinimum is the minimum absolute increase.
	DegradationMinimum string `yaml:"degradation-minimum" json:",omitempty"`
	// DegradationConsecutive controls the alert streak.
	DegradationConsecutive int `yaml:"degradation-consecutive" json:",omitempty"`
	// SuccessSummaries enables successful execution summaries.
	SuccessSummaries bool `yaml:"success-summaries"`
	// FailureMessages enables failed execution diagnostics.
	FailureMessages bool `yaml:"failure-messages"`
}

// SaveRequest converts a definition into a validated signal model without resolving receiver IDs.
func (s Signal) SaveRequest() (signal.SaveRequest, error) {
	schedule, err := s.Spec.Schedule.record()
	if err != nil {
		return signal.SaveRequest{}, err
	}

	m := signal.SaveRequest{
		Title:            s.Spec.Title,
		Description:      s.Spec.Description,
		PingAlias:        s.Spec.PingAlias,
		Labels:           s.Spec.Labels,
		Schedule:         schedule,
		StartImmediately: s.Spec.StartImmediately,
		Secure:           s.Spec.PingToken != nil,
		PingTokenHash:    s.TokenDigest,
		Metrics:          s.Spec.Metrics,
		SuccessSummaries: s.Spec.Execution.SuccessSummaries,
		FailureMessages:  s.Spec.Execution.FailureMessages,
	}

	if err := s.Spec.Execution.apply(&m); err != nil {
		return signal.SaveRequest{}, err
	}

	return m, m.Validate()
}

// record parses a schedule without silently accepting conflicting modes.
func (s Schedule) record() (signal.Schedule, error) {
	if s.Cron != "" && s.Every != "" {
		return signal.Schedule{}, errors.New("choose every or cron, not both")
	}

	if s.Cron == "" && s.Timezone != "" {
		return signal.Schedule{}, errors.New("timezone requires cron")
	}

	every, err := duration(s.Every, "every")
	if err != nil {
		return signal.Schedule{}, err
	}

	grace, err := duration(s.GracePeriod, "grace-period")
	if err != nil {
		return signal.Schedule{}, err
	}

	return signal.Schedule{
		ExpectedEvery: every,
		Cron:          s.Cron,
		Timezone:      s.Timezone,
		GracePeriod:   grace,
	}, nil
}

// apply parses execution durations into the domain record.
func (e Execution) apply(m *signal.SaveRequest) error {
	maxRuntime, err := duration(e.MaxRuntime, "max-runtime")
	if err != nil {
		return err
	}

	runtimeWarning, err := duration(e.RuntimeWarning, "runtime-warning")
	if err != nil {
		return err
	}

	heartbeatTimeout, err := duration(e.HeartbeatTimeout, "heartbeat-timeout")
	if err != nil {
		return err
	}

	progressTimeout, err := duration(e.ProgressTimeout, "progress-timeout")
	if err != nil {
		return err
	}

	degradation, err := e.degradationPolicy()
	if err != nil {
		return err
	}

	m.Limits.MaxRuntime = maxRuntime
	m.Limits.RuntimeWarning = runtimeWarning
	m.Limits.HeartbeatTimeout = heartbeatTimeout
	m.Limits.ProgressTimeout = progressTimeout

	m.Degradation = degradation

	return nil
}

// duration parses a named duration without exposing its raw input.
func duration(value, field string) (time.Duration, error) {
	if value == "" {
		return 0, nil
	}

	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("invalid %s duration", field)
	}

	return d, nil
}

// resolveToken resolves and hashes an explicit deployment credential.
func (s *Signal) resolveToken() error {
	if s.Spec.PingToken == nil {
		s.TokenDigest = nil
		return nil
	}

	input, err := s.Spec.PingToken.Input("ping-token")
	if err != nil {
		return err
	}

	value, err := secret.Read(input.Source, input.Value)
	if err != nil || !security.ValidSecret(value) {
		return errors.New("ping token must resolve to 32–256 URL-safe ASCII characters")
	}

	s.TokenDigest = security.Digest(value)

	return nil
}

// ReceiverReference resolves a local or explicitly global configuration key.
func ReceiverReference(group, reference string) (string, string) {
	if name, ok := strings.CutPrefix(reference, "global."); ok {
		return "", name
	}

	return group, reference
}

// degradationPolicy parses deployment-owned performance thresholds.
func (e Execution) degradationPolicy() (signal.DegradationPolicy, error) {
	minimum, err := duration(e.DegradationMinimum, "degradation-minimum")
	if err != nil {
		return signal.DegradationPolicy{}, err
	}
	policy := signal.DegradationPolicy{
		Percent:     e.DegradationPercent,
		Minimum:     minimum,
		Consecutive: e.DegradationConsecutive,
	}
	return policy, policy.Validate()
}
