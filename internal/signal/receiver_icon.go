package signal

import "github.com/containeroo/echo/internal/icon"

// ValidateReceiverPreferences requires at least one event and a valid icon selection.
func ValidateReceiverPreferences(r Receiver, catalog *icon.Catalog) error {
	if r.SkipMissing && r.SkipRestored {
		return InvalidField("notify_on", "Select at least one notification event.")
	}
	return validateReceiverIcon(r, catalog)
}

// validateReceiverIcon checks catalog selections and custom image upload requirements.
func validateReceiverIcon(r Receiver, catalog *icon.Catalog) error {
	if !validReceiverIconSelection(r.Icon, catalog) {
		return InvalidField("icon", "Select an available receiver icon.")
	}
	if len(r.IconData) > 0 && (r.Icon != icon.Custom || len(r.IconData) > icon.MaxUploadBytes) {
		return InvalidField("icon_data", "Select Custom and upload an image of at most 1 MiB.")
	}
	if r.Icon == icon.Custom && r.ID == "" && len(r.IconData) == 0 {
		return InvalidField("icon_data", "Choose an image to upload.")
	}
	return nil
}

// validReceiverIconSelection accepts default, custom, or installed catalog icons.
func validReceiverIconSelection(id string, catalog *icon.Catalog) bool {
	if id == "" || id == icon.Custom {
		return true
	}
	return catalog != nil && catalog.Contains(id)
}

// ReceiverBadge is non-sensitive metadata for one assigned receiver.
type ReceiverBadge struct {
	// ID identifies the assigned receiver.
	ID string `json:"id"`
	// Disabled indicates that notifications are muted on this signal.
	Disabled bool `json:"disabled"`
	// SkipMissing suppresses failure and runtime warnings.
	SkipMissing bool `json:"skip_missing"`
	// SkipRestored suppresses recovery notifications.
	SkipRestored bool `json:"skip_restored"`
	// Name is the receiver display label.
	Name string `json:"name"`
	// Kind selects the receiver's delivery adapter.
	Kind ReceiverKind `json:"kind"`
	// Icon is the selected catalog identifier or custom image; empty uses the kind default.
	Icon string `json:"icon"`
}
