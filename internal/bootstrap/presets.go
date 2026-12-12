package bootstrap

import (
	"fmt"

	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
)

// loadNotificationPresets loads and validates deployment-managed notification templates.
func loadNotificationPresets(directories []string) (presets.Catalog, error) {
	catalog, err := presets.Load(directories)
	if err != nil {
		return nil, fmt.Errorf("load notification templates: %w", err)
	}

	for kind, entries := range catalog {
		for _, preset := range entries {
			if err := notification.ValidatePresetTemplates(signal.ReceiverKind(kind), preset); err != nil {
				return nil, fmt.Errorf("parse notification preset %s/%s: %w", kind, preset.ID, err)
			}
		}
	}
	return catalog, nil
}
