package signal

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"github.com/containeroo/echo/pkg/ascii"
)

const (
	// maxSignalTitleLength bounds signal titles in bytes.
	maxSignalTitleLength = 256
	// maxPingAliasLength bounds readable ping aliases.
	maxPingAliasLength = 32
)

// Validate checks the submitted settings and update instructions before a write.
func (m SaveRequest) Validate() error {
	if err := validateOptionalID(m.ID); err != nil {
		return err
	}
	if err := m.Settings.Validate(); err != nil {
		return err
	}
	if err := validateReceiverAssignments(m); err != nil {
		return err
	}
	if !validPingTokenConfiguration(m) {
		return InvalidField("ping_token", "Invalid token configuration.")
	}

	return nil
}

// Validate checks configuration shared by manual saves and declarative reconciliation.
func (m Settings) Validate() error {
	if err := validatePingAlias(m.PingAlias); err != nil {
		return err
	}
	if strings.TrimSpace(m.Title) == "" || len(m.Title) > maxSignalTitleLength {
		return InvalidField("title", fmt.Sprintf("Enter a title of 1–%d characters.", maxSignalTitleLength))
	}
	if err := validateMetadata(m); err != nil {
		return err
	}

	if err := m.Limits.Validate(); err != nil {
		return err
	}
	if err := validateMetrics(m.Metrics); err != nil {
		return err
	}
	if err := m.Degradation.Validate(); err != nil {
		return err
	}

	return m.Schedule.Validate()
}

// validateReceiverAssignments rejects disabled destinations that are not assigned.
func validateReceiverAssignments(m SaveRequest) error {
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

// validPingTokenConfiguration accepts an absent digest or a SHA-256 digest on a secured signal.
func validPingTokenConfiguration(m SaveRequest) bool {
	return len(m.PingTokenHash) == 0 || (m.Secure && len(m.PingTokenHash) == sha256.Size)
}

// validPingAlias checks the syntax and size of a nonempty custom ping alias.
func validPingAlias(alias string) bool {
	return len(alias) <= maxPingAliasLength &&
		ascii.All(alias, ascii.IsLowerAlphanumeric[byte], "-") &&
		!strings.HasPrefix(alias, "-") && !strings.HasSuffix(alias, "-")
}
