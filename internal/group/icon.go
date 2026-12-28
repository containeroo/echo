package group

import (
	"encoding/hex"
	"slices"
)

// IconNames returns the built-in symbols in picker order.
func IconNames() []string {
	return []string{"folder", "server", "database", "cloud", "network", "storage", "shield", "users", "building", "code", "container", "house"}
}

// BuiltinIcon accepts an omitted icon as the default folder.
func BuiltinIcon(id string) bool {
	return id == "" || slices.Contains(IconNames(), id)
}

// Icon selects a built-in symbol, an uploaded image or the default folder.
type Icon struct {
	// ID is empty for the default folder and "custom" for an upload.
	ID string
	// Color is an optional RGB hex color for built-in symbols.
	Color string
	// Data holds a new upload. Empty data preserves an existing custom image.
	Data []byte
}

// ValidColor accepts a theme default or an opaque HTML color.
func ValidColor(value string) bool {
	if value == "" {
		return true
	}

	const rgbLength = 7 // #RRGGBB
	if len(value) != rgbLength || value[0] != '#' {
		return false
	}

	_, err := hex.DecodeString(value[1:])
	return err == nil
}
