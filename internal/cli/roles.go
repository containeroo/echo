package cli

import (
	"errors"
	"fmt"

	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/tinyflags"
)

const (
	// RoleServer serves the browser UI and REST API.
	RoleServer = "server"
	// RoleIngestion accepts signal reports.
	RoleIngestion = "ingestion"
	// RoleScheduler processes monitoring deadlines.
	RoleScheduler = "scheduler"
	// RoleDispatcher delivers queued notifications.
	RoleDispatcher = "dispatcher"
	// RoleMaintenance performs periodic housekeeping.
	RoleMaintenance = "maintenance"
)

// registerRoleFlags binds the runtime role list and validates the complete selection.
func registerRoleFlags(tf *tinyflags.FlagSet, roles *[]string) {
	defaults := []string{RoleServer, RoleIngestion, RoleScheduler, RoleDispatcher, RoleMaintenance}
	tf.StringSliceVar(roles, "roles", defaults, "Runtime roles (comma-separated or repeated)").
		Section(appkitconfig.SectionServer).
		Delimiter(",").
		TrimSpace().
		Choices(defaults...).
		ValidateAll(validateRoles)
}

// validateRoles requires a nonempty selection without duplicate components.
func validateRoles(roles []string) error {
	if len(roles) == 0 {
		return errors.New("at least one runtime role is required")
	}

	seen := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		if _, exists := seen[role]; exists {
			return fmt.Errorf("duplicate runtime role %q", role)
		}
		seen[role] = struct{}{}
	}
	return nil
}
